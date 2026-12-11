package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/peerbackup"
)

func peerPair(t *testing.T, h http.Handler, secret string) (*httptest.ResponseRecorder, peerCredential) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, peerPairPath, strings.NewReader(`{"secret":"`+secret+`","name":"sender"}`)))
	var cred peerCredential
	_ = json.Unmarshal(rec.Body.Bytes(), &cred)
	return rec, cred
}

func peerCall(h http.Handler, cred peerCredential, method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.SetBasicAuth(cred.Username, cred.Password)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPeerBackup_PairingAndIsolation(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.dataDir = t.TempDir()
	admin := loginTestSession(t, rt, db)
	h := rt.Handler()
	ctx := context.Background()

	anon := httptest.NewRecorder()
	h.ServeHTTP(anon, httptest.NewRequest(http.MethodPost, "/api/v1/peer-backups/codes", strings.NewReader(`{}`)))
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous code create = %d", anon.Code)
	}

	newSecret := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authedRequest(t, admin, http.MethodPost, "/api/v1/peer-backups/codes", `{"url":"https://203.0.113.10"}`))
		var out peerCodeResponse
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("create code = %d %s", rec.Code, rec.Body.String())
		}
		code, err := peerbackup.Decode(out.Code)
		if err != nil || code.URL != "https://203.0.113.10" {
			t.Fatalf("decode: %v %q", err, code.URL)
		}
		return code.Secret
	}

	secret := newSecret()
	rec, one := peerPair(t, h, secret)
	if rec.Code != http.StatusCreated || one.Password == "" {
		t.Fatalf("pair = %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := peerPair(t, h, secret); rec.Code != http.StatusUnauthorized {
		t.Errorf("reused code = %d", rec.Code)
	}
	if rec, _ := peerPair(t, h, "guess"); rec.Code != http.StatusUnauthorized {
		t.Errorf("unknown code = %d", rec.Code)
	}
	if err := db.CreatePeerPairingCode(ctx, peerHash("late"), time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if rec, _ := peerPair(t, h, "late"); rec.Code != http.StatusUnauthorized {
		t.Errorf("expired code = %d", rec.Code)
	}
	var stored string
	if err := db.QueryRowContext(ctx, `SELECT secret_hash FROM peer_backup_clients WHERE id = ?`, one.Username).Scan(&stored); err != nil || stored == one.Password {
		t.Fatalf("password must be stored hashed: %v", err)
	}
	_, two := peerPair(t, h, newSecret())

	base := peerbackup.Prefix + "backups"
	if got := peerCall(h, one, "MKCOL", base, "").Code; got != http.StatusCreated {
		t.Fatalf("mkcol = %d", got)
	}
	if got := peerCall(h, one, http.MethodPut, base+"/a.partial", strings.Repeat("x", 2<<20)).Code; got != http.StatusCreated {
		t.Fatalf("put = %d", got)
	}
	if got := peerCall(h, one, "MOVE", base+"/a.partial", "", "Destination", "https://x"+base+"/a").Code; got != http.StatusCreated {
		t.Fatalf("move = %d", got)
	}
	if got := peerCall(h, one, http.MethodGet, base+"/a", ""); got.Code != http.StatusOK || got.Body.Len() != 2<<20 {
		t.Fatalf("get = %d len %d", got.Code, got.Body.Len())
	}
	if got := peerCall(h, one, "PROPFIND", base, ""); got.Code != http.StatusMultiStatus || !strings.Contains(got.Body.String(), base+"/a<") {
		t.Fatalf("propfind = %d %s", got.Code, got.Body.String())
	}

	// A second peer sees only its own space.
	if got := peerCall(h, two, http.MethodGet, base+"/a", "").Code; got != http.StatusNotFound {
		t.Errorf("other peer read = %d", got)
	}
	if got := peerCall(h, peerCredential{Username: one.Username, Password: two.Password}, http.MethodGet, base+"/a", "").Code; got != http.StatusUnauthorized {
		t.Errorf("mismatched credential = %d", got)
	}
	if got := peerCall(h, peerCredential{}, http.MethodPut, base+"/b", "x").Code; got != http.StatusUnauthorized {
		t.Errorf("anonymous put = %d", got)
	}

	// The peer credential opens nothing else.
	for _, p := range []string{"/api/v1/backup-targets", "/api/v1/apps", "/api/v1/peer-backups/clients"} {
		if got := peerCall(h, one, http.MethodGet, p, "").Code; got != http.StatusUnauthorized {
			t.Errorf("peer credential on %s = %d", p, got)
		}
		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Authorization", "Bearer "+one.Password)
		bearerRec := httptest.NewRecorder()
		h.ServeHTTP(bearerRec, req)
		if bearerRec.Code != http.StatusUnauthorized {
			t.Errorf("peer password as bearer on %s = %d", p, bearerRec.Code)
		}
	}

	// Traversal and symlinks stay inside the space.
	outside := filepath.Join(rt.dataDir, "secret.txt")
	if err := os.WriteFile(outside, []byte("top"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(rt.dataDir, "peer-backups", one.Username, "link")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"link", "%2e%2e/%2e%2e/secret.txt", "..%2f..%2fsecret.txt", "backups/%2e%2e/%2e%2e/%2e%2e/secret.txt"} {
		got := peerCall(h, one, http.MethodGet, peerbackup.Prefix+p, "")
		body, _ := io.ReadAll(got.Body)
		if got.Code == http.StatusOK || strings.Contains(string(body), "top") {
			t.Errorf("escape via %q = %d", p, got.Code)
		}
	}
	if got := peerCall(h, one, "MOVE", base+"/a", "", "Destination", "https://x"+base+"/%2e%2e/%2e%2e/%2e%2e/out").Code; got != http.StatusBadRequest {
		t.Errorf("move traversal = %d", got)
	}

	if err := db.DeletePeerBackupClient(ctx, one.Username); err != nil {
		t.Fatal(err)
	}
	if got := peerCall(h, one, http.MethodGet, base+"/a", "").Code; got != http.StatusUnauthorized {
		t.Errorf("revoked peer = %d", got)
	}
}
