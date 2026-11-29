package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestEnvContractWrite_VaultMigrationOrderPassesInBlockMode(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "block")
	// Ref first, then unset the plain value: the ref keeps the key satisfied throughout.
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/vault-env/PORT", `{"path":"kv/app","key":"port"}`, http.StatusOK)
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web/env", `{"unset":["PORT"]}`, http.StatusOK)
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	if _, ok := svc.VaultEnv["PORT"]; !ok {
		t.Fatalf("vault ref lost: %v", svc.VaultEnv)
	}
}

func TestEnvContractWrite_DanglingDatabaseRefIsNotSatisfied(t *testing.T) {
	f := newEnvFixture(t)
	svc, _ := f.db.GetDesiredService(t.Context(), "web")
	svc.DatabaseEnv = map[string]store.DatabaseEnvRef{"DB_URL": {Database: "gone", Field: "url", Instance: store.DanglingDatabaseInstance}}
	if err := f.db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	requireEnvKey(t, f.db, "DB_URL")
	setEnvContractMode(f.rt, f.db, "block")
	// Already unsatisfied, so deleting the dead connection is not a new removal.
	f.do(t, f.cookie, http.MethodDelete, "/api/v1/apps/web/connections/DB_URL", "", http.StatusNoContent)
}

func TestEnvContractWrite_BulkSetEnvWarnRecordsEventPerApp(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	setEnvContractMode(f.rt, f.db, "warn")
	f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/bulk", `{"action":"set-env","names":["web"],"env_key":"PORT","env_value":""}`, http.StatusMultiStatus)
	evs, err := f.db.ListAppEvents(t.Context(), "web", nil, time.Time{}, []string{store.AppEventEnvContract}, 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("events = %v %v", evs, err)
	}
}

func TestEnvContractWrite_RefusalForDetachedWrites(t *testing.T) {
	f := newEnvFixture(t)
	requireEnvKey(t, f.db, "PORT")
	current, _ := f.db.GetDesiredService(t.Context(), "web")
	target := envContractTarget(current)
	delete(target.Env, "PORT")

	setEnvContractMode(f.rt, f.db, "block")
	if msg, _ := f.rt.envContractRefusal(t.Context(), current, target); msg == "" {
		t.Fatal("block mode did not refuse a restore that drops a required key")
	}

	setEnvContractMode(f.rt, f.db, "warn")
	msg, done := f.rt.envContractRefusal(t.Context(), current, target)
	if msg != "" {
		t.Fatalf("warn mode refused: %s", msg)
	}
	done()
	evs, err := f.db.ListAppEvents(t.Context(), "web", nil, time.Time{}, []string{store.AppEventEnvContract}, 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("events = %v %v", evs, err)
	}
}
