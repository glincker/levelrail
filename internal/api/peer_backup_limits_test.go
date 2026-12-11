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

	"github.com/glincker/levelrail/internal/peerbackup"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func newPeerReceiver(t *testing.T) (*Router, *http.Cookie, peerCredential) {
	t.Helper()
	rt, db := newTestRouter(t)
	rt.dataDir = t.TempDir()
	admin := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, admin, http.MethodPost, "/api/v1/peer-backups/codes", `{"url":"https://203.0.113.10"}`))
	var out peerCodeResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("create code = %d %s", rec.Code, rec.Body.String())
	}
	code, err := peerbackup.Decode(out.Code)
	if err != nil {
		t.Fatal(err)
	}
	res, cred := peerPair(t, rt.Handler(), code.Secret)
	if res.Code != http.StatusCreated {
		t.Fatalf("pair = %d", res.Code)
	}
	return rt, admin, cred
}

func setPeerSetting(t *testing.T, rt *Router, key, value string) {
	t.Helper()
	if _, err := rt.runtimeSettings.Set(context.Background(), key, json.RawMessage(value), "test"); err != nil {
		t.Fatal(err)
	}
}

func TestPeerBackup_Quota(t *testing.T) {
	rt, _, cred := newPeerReceiver(t)
	h := rt.Handler()
	setPeerSetting(t, rt, runtimesettings.KeyBackupPeerQuotaMiB, "2")
	base := peerbackup.Prefix
	mib := strings.Repeat("x", 1<<20)

	if got := peerCall(h, cred, http.MethodPut, base+"a", mib).Code; got != http.StatusCreated {
		t.Fatalf("first put = %d", got)
	}
	if got := peerCall(h, cred, http.MethodPut, base+"b", mib+"y").Code; got != http.StatusInsufficientStorage {
		t.Errorf("put over quota by declared length = %d", got)
	}
	// Overwriting counts only the new size.
	if got := peerCall(h, cred, http.MethodPut, base+"a", mib+mib).Code; got != http.StatusCreated {
		t.Errorf("overwrite = %d", got)
	}
	if got := peerCall(h, cred, http.MethodPut, base+"c", "z").Code; got != http.StatusInsufficientStorage {
		t.Errorf("put when full = %d", got)
	}

	// A live change applies to the next upload, and a body of unknown length is stopped while read.
	setPeerSetting(t, rt, runtimesettings.KeyBackupPeerQuotaMiB, "3")
	req := httptest.NewRequest(http.MethodPut, base+"d", io.MultiReader(strings.NewReader(mib), strings.NewReader("y")))
	req.ContentLength = -1
	req.SetBasicAuth(cred.Username, cred.Password)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusInsufficientStorage {
		t.Errorf("unknown length over quota = %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(rt.peerDir(cred.Username), "d")); !os.IsNotExist(err) {
		t.Errorf("partial file left behind: %v", err)
	}
}

func TestPeerBackup_ConcurrentUploadCapAndSharedQuota(t *testing.T) {
	rt, _, cred := newPeerReceiver(t)
	h := rt.Handler()
	setPeerSetting(t, rt, runtimesettings.KeyBackupPeerMaxPuts, "1")

	body, feed := io.Pipe()
	req := httptest.NewRequest(http.MethodPut, peerbackup.Prefix+"slow", body)
	req.SetBasicAuth(cred.Username, cred.Password)
	first := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ServeHTTP(first, req)
	}()
	// The write returns once the handler is reading, so the slot is taken.
	if _, err := feed.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if got := peerCall(h, cred, http.MethodPut, peerbackup.Prefix+"other", "y").Code; got != http.StatusTooManyRequests {
		t.Errorf("second concurrent put = %d", got)
	}
	_ = feed.Close()
	<-done
	if first.Code != http.StatusCreated {
		t.Fatalf("first put = %d", first.Code)
	}
	if got := peerCall(h, cred, http.MethodPut, peerbackup.Prefix+"other", "y").Code; got != http.StatusCreated {
		t.Errorf("put after the slot freed = %d", got)
	}
}

func TestPeerBackup_RevokeDeletesFilesAndAudits(t *testing.T) {
	rt, admin, cred := newPeerReceiver(t)
	h := rt.Handler()
	peerPair(t, h, "wrong")
	if got := peerCall(h, cred, http.MethodPut, peerbackup.Prefix+"a", "data").Code; got != http.StatusCreated {
		t.Fatalf("put = %d", got)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, authedRequest(t, admin, http.MethodDelete, "/api/v1/peer-backups/clients/"+cred.Username+"?delete_files=true", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(rt.peerDir(cred.Username)); !os.IsNotExist(err) {
		t.Errorf("files kept: %v", err)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, authedRequest(t, admin, http.MethodGet, "/api/v1/audit-log?limit=100", ""))
	log := rec.Body.String()
	for _, want := range []string{"peer_backup.code_create", "peer_backup.redeem", `"status_code":401`, "peer_backup.revoke", cred.Username + " delete_files"} {
		if !strings.Contains(log, want) {
			t.Errorf("audit log lacks %q: %s", want, log)
		}
	}
	if strings.Contains(log, cred.Password) {
		t.Error("audit log holds the credential")
	}
}

func TestPeerBackup_HTTPSOnly(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.dataDir = t.TempDir()
	admin := loginTestSession(t, rt, db)
	sender, sdb := newTestRouterWithBackupSecrets(t, &fakeBackupSecretsSetter{})
	WithBackupProtection(&fakeBackupProtection{}, sdb)(sender)
	senderAdmin := loginTestSession(t, sender, sdb)
	allowPrivateWebDAV(t)

	for _, bad := range []string{"http://203.0.113.10", "https://203.0.113.10/x#", "https://203.0.113.10?a=1", "https://u:p@203.0.113.10"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, admin, http.MethodPost, "/api/v1/peer-backups/codes", `{"url":"`+bad+`"}`))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("code for %q = %d", bad, rec.Code)
		}
		code := peerbackup.Code{URL: bad, Secret: "s"}.Encode()
		rec = httptest.NewRecorder()
		sender.Handler().ServeHTTP(rec, authedRequest(t, senderAdmin, http.MethodPost, "/api/v1/backup-targets/pair-peer", `{"name":"p","code":"`+code+`"}`))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("pair-peer with %q = %d %s", bad, rec.Code, rec.Body.String())
		}
	}
}
