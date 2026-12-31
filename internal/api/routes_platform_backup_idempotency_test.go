package api

import (
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

func TestIdempotency_BackupNowRunsOnce(t *testing.T) {
	runner := newFakeBackupRunner()
	rt, db := newTestRouterWithBackupRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedRedisDatabaseForTest(t, db)
	seedBackupTargetForAPI(t, db)

	path, body := "/api/v1/databases/main/backups", `{"target_id":"bkt_test1"}`
	first := postWithKey(t, rt, cookie, path, body, "backup-1")
	assertReplayed(t, first, postWithKey(t, rt, cookie, path, body, "backup-1"), http.StatusAccepted)
	<-runner.calls
	if len(runner.calls) != 0 {
		t.Errorf("a replayed request started another backup")
	}
}

func TestIdempotency_DatabaseRestartRunsOnce(t *testing.T) {
	fake := &restartRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}}
	db := openTestDB(t)
	secrets := &fakeSecretSetter{resolveValues: map[string]string{"main/" + database.PostgresPasswordEnvKey: "test-value"}}
	rt := NewRouter(discardLogger(), testBrand(), db, WithSecretSetter(secrets), WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }))
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(t.Context(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	path := "/api/v1/databases/main/restart"
	first := postWithKey(t, rt, cookie, path, "", "restart-1")
	assertReplayed(t, first, postWithKey(t, rt, cookie, path, "", "restart-1"), http.StatusOK)
	if len(fake.removed) != 1 {
		t.Errorf("removed = %v, want one restart", fake.removed)
	}
}

func TestIdempotency_DatabaseNotFoundIsNotReplayed(t *testing.T) {
	runner := newFakeBackupRunner()
	fake := &restartRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}}
	for _, tc := range []struct {
		name, path, body string
		want             int
	}{
		{"backup", "/api/v1/databases/main/backups", `{"target_id":"bkt_test1"}`, http.StatusAccepted},
		{"restart", "/api/v1/databases/main/restart", "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTestDB(t)
			secrets := &fakeSecretSetter{resolveValues: map[string]string{"main/" + database.PostgresPasswordEnvKey: "test-value"}}
			rt := NewRouter(discardLogger(), testBrand(), db, WithBackupRunner(runner), WithSecretSetter(secrets),
				WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }))
			cookie := loginTestSession(t, rt, db)
			seedBackupTargetForAPI(t, db)

			if rec := postWithKey(t, rt, cookie, tc.path, tc.body, "retry-1"); rec.Code != http.StatusNotFound {
				t.Fatalf("missing database = %d, want 404: %s", rec.Code, rec.Body.String())
			}
			if err := db.SaveDesiredDatabase(t.Context(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
				t.Fatalf("seed: %v", err)
			}
			rec := postWithKey(t, rt, cookie, tc.path, tc.body, "retry-1")
			if rec.Code != tc.want || rec.Header().Get(headerIdempotentReplayed) != "" {
				t.Errorf("retry = %d replayed %q, want a fresh %d: %s", rec.Code, rec.Header().Get(headerIdempotentReplayed), tc.want, rec.Body.String())
			}
			if tc.name == "backup" && rec.Code == tc.want {
				<-runner.calls
			}
		})
	}
}

func TestIdempotency_BackupTargetNotFoundIsNotReplayed(t *testing.T) {
	runner := newFakeBackupRunner()
	rt, db := newTestRouterWithBackupRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedRedisDatabaseForTest(t, db)

	path, body := "/api/v1/databases/main/backups", `{"target_id":"bkt_test1"}`
	if rec := postWithKey(t, rt, cookie, path, body, "retry-1"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing target = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	seedBackupTargetForAPI(t, db)
	rec := postWithKey(t, rt, cookie, path, body, "retry-1")
	if rec.Code != http.StatusAccepted || rec.Header().Get(headerIdempotentReplayed) != "" {
		t.Fatalf("retry = %d replayed %q, want a fresh 202: %s", rec.Code, rec.Header().Get(headerIdempotentReplayed), rec.Body.String())
	}
	<-runner.calls
}
