package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type failingKeysSecrets struct{ SecretSetter }

func (failingKeysSecrets) ListKeys(context.Context, string) ([]store.SecretKeyInfo, error) {
	return nil, errors.New("secret store down")
}

func TestEnvContractWrite_DeleteConnectionBlocksRequiredKey(t *testing.T) {
	f := newEnvFixture(t)
	if err := f.db.SetServiceDatabaseEnvVar(t.Context(), "web", "DB_URL", &store.DatabaseEnvRef{Database: "main", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	requireEnvKey(t, f.db, "DB_URL")
	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodDelete, "/api/v1/apps/web/connections/DB_URL", "", http.StatusConflict)
	assertBlocked(t, rec.Body, "DB_URL")
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	if _, ok := svc.DatabaseEnv["DB_URL"]; !ok {
		t.Fatal("blocked delete removed the connection")
	}

	setEnvContractMode(f.rt, f.db, "warn")
	rec = f.do(t, f.cookie, http.MethodDelete, "/api/v1/apps/web/connections/DB_URL", "", http.StatusNoContent)
	if rec.Header().Get(envContractWarningHeader) != "DB_URL" {
		t.Fatalf("warning header = %q", rec.Header().Get(envContractWarningHeader))
	}
}

func TestEnvContractWrite_BulkSetEnvSkipsViolationsAndDryRunAgrees(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "block")
	for _, dry := range []string{"false", "true"} {
		rec := f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/bulk", `{"action":"set-env","names":["web"],"env_key":"PORT","env_value":"","dry_run":`+dry+`}`, http.StatusMultiStatus)
		if !strings.Contains(rec.Body.String(), bulkStatusSkipped) {
			t.Fatalf("dry_run=%s body = %s", dry, rec.Body.String())
		}
	}
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	if svc.Env["PORT"] != "3000" {
		t.Fatalf("bulk blanked a required key: %v", svc.Env)
	}
}

func TestEnvContractWrite_EmptyRequiredSecretRuleStoredPlainBlocks(t *testing.T) {
	f := newEnvFixture(t)
	if err := f.db.ReplaceEnvContract(t.Context(), "web", []store.EnvContractRule{{Key: "PORT", Required: true, Secret: true}}); err != nil {
		t.Fatal(err)
	}
	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"set":{"PORT":""}}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "PORT")
}

func TestEnvContractWrite_GuardIsCheapWithoutContractOrWhenOff(t *testing.T) {
	f := newEnvFixture(t)
	f.rt.secrets = failingKeysSecrets{f.rt.secrets}
	setEnvContractMode(f.rt, f.db, "block")
	svc, _ := f.db.GetDesiredService(t.Context(), "other")
	target := envContractTarget(svc)
	delete(target.Env, "PORT")
	if _, ok := f.rt.envContractWriteGuardService(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/x", nil), svc, target); !ok {
		t.Fatal("an app with no contract must not hit the secret store")
	}
	if err := f.db.ReplaceEnvContract(t.Context(), "other", []store.EnvContractRule{{Key: "PORT", Required: true}}); err != nil {
		t.Fatal(err)
	}
	setEnvContractMode(f.rt, f.db, "off")
	if _, ok := f.rt.envContractWriteGuardService(httptest.NewRecorder(), httptest.NewRequest(http.MethodPut, "/x", nil), svc, target); !ok {
		t.Fatal("mode off must not hit the secret store")
	}
}

func TestEnvContractWrite_DryRunReportsButNeverRecords(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	const path = "/api/v1/apps/web/env/apply"

	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodPost, path, `{"dry_run":true,"unset":["PORT"]}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "PORT")
	rec = f.do(t, f.cookie, http.MethodPost, path, `{"dry_run":true,"expected_version":9999,"unset":["PORT"]}`, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), EnvApplyCodeVersionConflict) {
		t.Fatalf("stale version must win over the contract: %s", rec.Body.String())
	}

	setEnvContractMode(f.rt, f.db, "warn")
	rec = f.do(t, f.cookie, http.MethodPost, path, `{"dry_run":true,"unset":["PORT"]}`, http.StatusOK)
	if h := rec.Header().Get(envContractWarningHeader); h != "" {
		t.Fatalf("dry run set the header: %q", h)
	}
	evs, err := f.db.ListAppEvents(t.Context(), "web", nil, time.Time{}, []string{store.AppEventEnvContract}, 10)
	if err != nil || len(evs) != 0 {
		t.Fatalf("dry run recorded events = %v %v", evs, err)
	}
}

func TestEnvContractWrite_GuardedHandlersHoldTheAppLock(t *testing.T) {
	f := newEnvFixture(t)
	reqs := []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"img:v1","port":3000,"env":{"PORT":"3000"}}`},
		{http.MethodDelete, "/api/v1/apps/web/secrets/DB_PASSWORD", ""},
		{http.MethodDelete, "/api/v1/apps/web/vault-env/X", ""},
		{http.MethodDelete, "/api/v1/apps/web/connections/X", ""},
		{http.MethodPost, "/api/v1/apps/web/env/check/fix", `{"kind":"x","key":"PORT"}`},
		{http.MethodPost, "/api/v1/apps/bulk", `{"action":"set-env","names":["web"],"env_key":"A","env_value":"1"}`},
	}
	for _, c := range reqs {
		unlock := lockAppName("web")
		done := make(chan struct{})
		go func() {
			f.serve(authedRequest(t, f.cookie, c.method, c.path, c.body))
			close(done)
		}()
		select {
		case <-done:
			t.Errorf("%s %s ran while the app lock was held", c.method, c.path)
		case <-time.After(150 * time.Millisecond):
		}
		unlock()
		<-done
	}
}

func TestEnvContractWrite_RollbackWarnNotRecordedWhenApprovalPending(t *testing.T) {
	rt, db, requester, _ := newProtectedSafetyRouter(t, inspectResolver{})
	svc, _ := db.GetDesiredService(t.Context(), "web")
	svc.Env = map[string]string{"PORT": "80", "NEEDED": "x"}
	if err := db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	requireEnvKey(t, db, "NEEDED")
	seedTarget(t, db, store.DeployAttempt{
		ID: "dep_old", Image: "levelrail/web:0", ImageDigest: "sha256:aaa", DigestReason: store.DigestReasonResolved,
		Snapshot: store.DeployAttemptSnapshot{Env: []store.DeployAttemptEnvKey{{Key: "PORT", Kind: store.DeployAttemptEnvKindLiteral, Value: "80"}}},
	})
	setEnvContractMode(rt, db, "warn")
	rec := rollbackTo(rt, requester, t, "dep_old", `{"confirm":true}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "pending_approval") {
		t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
	}
	if h := rec.Header().Get(envContractWarningHeader); h != "" {
		t.Fatalf("header set though nothing was restored: %q", h)
	}
	evs, err := db.ListAppEvents(t.Context(), "web", nil, time.Time{}, []string{store.AppEventEnvContract}, 10)
	if err != nil || len(evs) != 0 {
		t.Fatalf("events = %v %v", evs, err)
	}
}
