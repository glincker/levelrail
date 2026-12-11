package api

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"filippo.io/age"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/peerbackup"
)

// Call after every NewRouter, which points the source back at the runtime settings.
func allowPrivateWebDAV(t *testing.T) {
	t.Helper()
	set := func(allow bool) {
		backup.SetWebDAVSource(func() backup.WebDAVSettings {
			return backup.WebDAVSettings{AllowPrivate: allow, HeaderTimeout: 10 * time.Second, Idle: 10 * time.Second,
				Request: 30 * time.Second, MaxResponse: 1 << 20, MaxEntries: 100, MaxDepth: 8}
		})
	}
	set(true)
	t.Cleanup(func() { set(false) })
}

// pairSender pairs a fresh sending instance with the receiver and returns the saved destination.
func pairSender(t *testing.T, receiver *Router, admin *http.Cookie, srv *httptest.Server) backup.Destination {
	t.Helper()
	rec := httptest.NewRecorder()
	receiver.Handler().ServeHTTP(rec, authedRequest(t, admin, http.MethodPost, "/api/v1/peer-backups/codes", `{"url":"`+srv.URL+`"}`))
	var code peerCodeResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &code) != nil {
		t.Fatalf("create code = %d %s", rec.Code, rec.Body.String())
	}

	vault := &fakeBackupSecretsSetter{}
	db := openTestDB(t)
	sender := NewRouter(discardLogger(), testBrand(), db, WithBackupSecrets(vault), WithBackupProtection(&fakeBackupProtection{}, db))
	sender.peerHTTP = func() (*http.Client, error) { return srv.Client(), nil }
	allowPrivateWebDAV(t)
	rec = httptest.NewRecorder()
	sender.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, sender, db), http.MethodPost,
		"/api/v1/backup-targets/pair-peer", `{"name":"peer","code":"`+code.Code+`"}`))
	var target backupTargetResource
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &target) != nil {
		t.Fatalf("pair-peer = %d %s", rec.Code, rec.Body.String())
	}
	saved, err := db.GetBackupTarget(context.Background(), target.ID)
	if err != nil || !saved.EncryptDumps || !saved.Peer {
		t.Fatalf("saved target: %v, encrypt = %v, peer = %v", err, saved.EncryptDumps, saved.Peer)
	}
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	dest := backup.Destination{Endpoint: saved.Endpoint, Bucket: saved.Bucket, Peer: saved.Peer, CABundle: string(ca)}
	for _, c := range vault.calls {
		switch c.envKey {
		case "access_key_id":
			dest.AccessKeyID = c.plaintext
		case "secret_access_key":
			dest.SecretAccessKey = c.plaintext
		}
	}
	return dest
}

func TestPeerBackup_RealClientEncryptedOnlyAndRestore(t *testing.T) {
	receiver, rdb := newTestRouter(t)
	receiver.dataDir = t.TempDir()
	admin := loginTestSession(t, receiver, rdb)
	allowPrivateWebDAV(t)
	srv := httptest.NewTLSServer(receiver.Handler())
	defer srv.Close()
	ctx := context.Background()
	client := backup.Routed{}

	dest := pairSender(t, receiver, admin, srv)
	if !dest.IsPeer() {
		t.Fatalf("destination not recognised as a peer: %q", dest.Endpoint)
	}

	archive := bytes.Repeat([]byte("volume contents "), 1<<14)
	zstdOnly := (&backup.Sealer{}).Seal(bytes.NewReader(archive))
	defer func() { _ = zstdOnly.Close() }()
	for name, r := range map[string]io.Reader{"raw": bytes.NewReader(archive), "compressed": zstdOnly, "empty": strings.NewReader("")} {
		if err := client.Upload(ctx, dest, "volumes/web/data/"+name, r, -1); !errors.Is(err, backup.ErrPeerNeedsEncryption) {
			t.Errorf("%s upload err = %v, want ErrPeerNeedsEncryption", name, err)
		}
	}
	if got, err := client.List(ctx, dest, ""); err != nil || len(got) != 0 {
		t.Fatalf("refused uploads left objects: %v %v", got, err)
	}

	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	sealer := &backup.Sealer{Recipients: []age.Recipient{identity.Recipient()}, Identities: []age.Identity{identity}}
	const key = "volumes/web/data/one.tar.zst.age"
	sealed := sealer.Seal(bytes.NewReader(archive))
	defer func() { _ = sealed.Close() }()
	if err := client.Upload(ctx, dest, key, sealed, -1); err != nil {
		t.Fatalf("sealed upload: %v", err)
	}

	objects, err := client.List(ctx, dest, "volumes/web/data/")
	if err != nil || len(objects) != 1 || objects[0].Key != key {
		t.Fatalf("list = %+v, %v", objects, err)
	}
	rc, err := client.Download(ctx, dest, key)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	stored, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || bytes.Contains(stored, []byte("volume contents")) {
		t.Fatalf("stored object is readable: %v", err)
	}
	if err := client.Upload(ctx, dest, "copies/seekable", bytes.NewReader(stored), int64(len(stored))); err != nil {
		t.Fatalf("seekable upload: %v", err)
	}
	plain, err := backup.OpenSealed(bytes.NewReader(stored), backup.CodecZstdAge, sealer.Identities)
	if err != nil {
		t.Fatalf("restore open: %v", err)
	}
	restored, err := io.ReadAll(plain)
	_ = plain.Close()
	if err != nil || !bytes.Equal(restored, archive) {
		t.Fatalf("restored %d bytes, want %d: %v", len(restored), len(archive), err)
	}

	// Connection test and drill samples are not user data, so they stay allowed.
	if _, err := client.Probe(ctx, dest); err != nil {
		t.Errorf("probe: %v", err)
	}
	if err := client.Upload(ctx, dest, backup.DrillObjectPrefix+"x", strings.NewReader("sample"), 6); err != nil {
		t.Errorf("drill sample: %v", err)
	}

	other := pairSender(t, receiver, admin, srv)
	if rc, err := client.Download(ctx, other, key); err == nil {
		_ = rc.Close()
		t.Error("a second peer read the first peer's object")
	}
	outside := dest
	outside.Endpoint, outside.Bucket, outside.Peer = backup.WebDAVEndpointScheme+srv.URL, "api/v1", false
	// No PROPFIND route exists out there, so the client sees an error or an empty collection, never entries.
	if got, _ := client.List(ctx, outside, "apps"); len(got) != 0 {
		t.Errorf("peer credential listed outside its space: %+v", got)
	}
	if err := client.Upload(ctx, outside, "apps", bytes.NewReader(stored), int64(len(stored))); err == nil {
		t.Error("peer credential wrote to the API")
	}
	if rc, err := client.Download(ctx, outside, "apps"); err == nil {
		_ = rc.Close()
		t.Error("peer credential read the API")
	}
	escape := dest
	escape.Bucket = "../../backup-targets"
	if rc, err := client.Download(ctx, escape, "x"); err == nil {
		_ = rc.Close()
		t.Error("directory traversal left the space")
	}

	if err := client.Delete(ctx, dest, key); err != nil {
		t.Errorf("delete: %v", err)
	}
	if err := rdb.DeletePeerBackupClient(ctx, dest.AccessKeyID); err != nil {
		t.Fatal(err)
	}
	if _, err := client.List(ctx, dest, ""); err == nil {
		t.Error("revoked peer still lists")
	}
}

func TestPeerBackup_PairPeerRefusedCode(t *testing.T) {
	receiver, _ := newTestRouter(t)
	receiver.dataDir = t.TempDir()
	srv := httptest.NewTLSServer(receiver.Handler())
	defer srv.Close()

	vault := &fakeBackupSecretsSetter{}
	db := openTestDB(t)
	sender := NewRouter(discardLogger(), testBrand(), db, WithBackupSecrets(vault), WithBackupProtection(&fakeBackupProtection{}, db))
	allowPrivateWebDAV(t)
	sender.peerHTTP = func() (*http.Client, error) { return srv.Client(), nil }
	code := peerbackup.Code{URL: srv.URL, Secret: "never-issued"}.Encode()
	rec := httptest.NewRecorder()
	sender.Handler().ServeHTTP(rec, authedRequest(t, loginTestSession(t, sender, db), http.MethodPost,
		"/api/v1/backup-targets/pair-peer", `{"name":"peer","code":"`+code+`"}`))
	if rec.Code != http.StatusBadGateway || len(vault.calls) != 0 {
		t.Fatalf("pair-peer = %d, secrets stored = %d, body %s", rec.Code, len(vault.calls), rec.Body.String())
	}
}
