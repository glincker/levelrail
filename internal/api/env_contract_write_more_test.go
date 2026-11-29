package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/envcontract"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/store"
)

func TestEnvContractWrite_UpdateAppBlocksRemoval(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"img:v1","port":3000,"env":{"OTHER":"1"}}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "PORT")
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	if svc.Env["PORT"] != "3000" {
		t.Fatalf("blocked update changed env: %v", svc.Env)
	}
}

func TestEnvContractWrite_DeleteSecretAndVaultClearBlock(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "DB_PASSWORD")
	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodDelete, "/api/v1/apps/web/secrets/DB_PASSWORD", "", http.StatusConflict)
	assertBlocked(t, rec.Body, "DB_PASSWORD")

	requireEnvKey(t, f.db, "VAULT_KEY")
	ref := store.VaultEnvRef{Path: "kv/app", Key: "k"}
	if err := f.db.SetServiceVaultEnvVar(t.Context(), "web", "VAULT_KEY", &ref); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, f.cookie, http.MethodDelete, "/api/v1/apps/web/vault-env/VAULT_KEY", "", http.StatusConflict)
	assertBlocked(t, rec.Body, "VAULT_KEY")
}

func TestEnvContractWrite_FixEnvBlocksDatabaseRefRemoval(t *testing.T) {
	f := newEnvFixture(t)
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	svc.DatabaseEnv = map[string]store.DatabaseEnvRef{"DB_URL": {Database: "gone", Field: "url"}}
	if err := f.db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	requireEnvKey(t, f.db, "DB_URL")
	setEnvContractMode(f.rt, f.db, "block")
	rec := f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/check/fix", `{"kind":"`+envFindingDanglingDatabase+`","key":"DB_URL"}`, http.StatusConflict)
	assertBlocked(t, rec.Body, "DB_URL")
}

func TestEnvContractWrite_RemovedRequiredOnlyForgivesMissingOrEmpty(t *testing.T) {
	before := []envcontract.Violation{{Key: "A", Kind: envcontract.KindMalformed}, {Key: "B", Kind: envcontract.KindEmpty}}
	after := []envcontract.Violation{{Key: "A", Kind: envcontract.KindMissing}, {Key: "B", Kind: envcontract.KindMissing}}
	got := removedRequired(before, after)
	if len(got) != 1 || got[0].Key != "A" {
		t.Fatalf("got %v", got)
	}
}

func TestEnvContractWrite_OpaqueHomeUnsetIsNotRemoval(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "DB_PASSWORD")
	setEnvContractMode(f.rt, f.db, "block")
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"unset":["DB_PASSWORD"]}`, http.StatusOK)
	f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/apply", `{"unset":["DB_PASSWORD"]}`, http.StatusOK)
}

func TestEnvContractWrite_WarnRecordsOnlyAfterSuccessfulWrite(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "warn")
	rec := f.serve(authedRequest(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"set":{"PORT":"","DB_PASSWORD":"x"}}`))
	if rec.Code != http.StatusConflict {
		t.Fatalf("code = %d %s", rec.Code, rec.Body.String())
	}
	if h := rec.Header().Get(envContractWarningHeader); h != "" {
		t.Fatalf("header set on a failed write: %q", h)
	}
	evs, err := f.db.ListAppEvents(t.Context(), "web", nil, time.Time{}, []string{store.AppEventEnvContract}, 10)
	if err != nil || len(evs) != 0 {
		t.Fatalf("events = %v %v", evs, err)
	}
}

func TestEnvContractWrite_UnreadableCallerGetsNoKeys(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "block")
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	target := envContractTarget(svc)
	delete(target.Env, "PORT")
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPut, "/x", nil)
	if _, ok := f.rt.envContractWriteGuardService(rec, r, svc, target); ok {
		t.Fatal("want block")
	}
	body := rec.Body.String()
	if rec.Code != http.StatusConflict || strings.Contains(body, "PORT") || !strings.Contains(body, failure.CodeEnvContractBlocked) {
		t.Fatalf("%d %s", rec.Code, body)
	}
}

func TestEnvContractWrite_PutHoldsAppLock(t *testing.T) {
	f := newEnvFixture(t)
	unlock := lockAppName("web")
	done := make(chan struct{})
	go func() {
		f.serve(authedRequest(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"set":{"X":"1"}}`))
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("put ran while the app lock was held")
	case <-time.After(150 * time.Millisecond):
	}
	unlock()
	<-done
}
