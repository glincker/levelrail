package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func assertErrorBody(t *testing.T, rec *httptest.ResponseRecorder, status int, want, leak string) {
	t.Helper()
	body := rec.Body.String()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, status, body)
	}
	if !strings.Contains(body, want) || strings.Contains(body, leak) {
		t.Errorf("body = %s, want %q and not %q", body, want, leak)
	}
}

func TestSSHPreflightErrorNamesCauseWithoutAddress(t *testing.T) {
	cause := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
	fake := &fakeSSHProvisioner{scanErr: fmt.Errorf("sshprovision: read host key from 10.9.8.7:22: %w", cause)}
	rt, db := newTestRouterWithSSHProvisioning(t, fake)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/ssh-provision/preflight", `{"host":"server.example"}`))
	assertErrorBody(t, rec, http.StatusBadGateway, "refused the connection", "10.9.8.7")
}

func TestSetGitSourceSecretFailureSaysNothingConnected(t *testing.T) {
	fake := newFakeGitSourceSecrets()
	fake.setErr = errors.New("open /var/lib/secret-path: denied")
	rt, db := newTestRouterWithGitSourceSecrets(t, fake)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/git-source", `{"repo_url":"https://github.com/org/web.git"}`))
	assertErrorBody(t, rec, http.StatusInternalServerError, "was not connected", "secret-path")
}

type failingComposeSecrets struct{ ComposeSecretStore }

func (failingComposeSecrets) SetValue(context.Context, string, string, string) error {
	return errors.New("open /var/lib/secret-path: denied")
}

func TestDeployComposeSecretFailureSaysNotDeployed(t *testing.T) {
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey: %v", err)
	}
	rt := NewRouter(discardLogger(), testBrand(), db, WithComposeSecrets(failingComposeSecrets{secrets.NewManager(db, mk)}))
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/myapp/compose", magicVarComposeYAML))
	assertErrorBody(t, rec, http.StatusInternalServerError, "was not deployed", "secret-path")
}

func TestCreateBucketPrefixClashSaysBucketExists(t *testing.T) {
	e, d := newBucketEnv(t)
	first := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"uploads","target_id":"`+d.ID+`","app_name":"web"}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("first = %d: %s", first.Code, first.Body.String())
	}
	rec := e.do(t, http.MethodPost, "/api/v1/storage/buckets", `{"name":"media","target_id":"`+d.ID+`","app_name":"web"}`)
	assertErrorBody(t, rec, http.StatusConflict, "was created but not linked", "UNIQUE")
}

func TestTriggerRestoreDiskFullHidesDataDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dir)
	t.Setenv("APP_MIN_BACKUP_DISK_MB", "999999999")
	rt, db := newTestRouterWithBackupDownloader(t, &fakeBackupDownloader{})
	rt.restoreRunner = noopRestoreRunner{}
	cookie := loginTestSession(t, rt, db)
	seedBackupTargetForAPI(t, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "orders", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedSucceededBackupForAPI(t, db, "orders")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/orders/restore", `{"backup_id":"bkh_1"}`))
	assertErrorBody(t, rec, http.StatusInsufficientStorage, "nothing was changed", dir)
}
