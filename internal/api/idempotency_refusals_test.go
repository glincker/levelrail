package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type unreadableIdempotencyStore struct{ IdempotencyStore }

func (unreadableIdempotencyStore) GetIdempotencyRecord(context.Context, string, string) (store.IdempotencyRecord, bool, error) {
	return store.IdempotencyRecord{}, false, errors.New("record store unreadable")
}

func TestIdempotency_InPlaceRestoreRefusedWhenRecordUnreadable(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.idempotency = unreadableIdempotencyStore{rt.idempotency}
	seedRedisDatabaseForTest(t, db)
	if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "web", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	for _, path := range []string{
		"/api/v1/databases/main/restore",
		"/api/v1/databases/main/pitr-restore",
		"/api/v1/databases/main/restore-table",
		"/api/v1/apps/web/volumes/data/restore",
		"/api/v1/apps/web/compose-db-services/db/backups/run/restore",
	} {
		if rec := postWithKey(t, rt, cookie, path, "{}", "restore-1"); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s = %d, want 503: %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestIdempotency_MissingJobIsNotReplayed(t *testing.T) {
	runner := newFakeScheduledTaskRunner()
	rt, db := newTestRouterWithScheduledTaskRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "latejobs")

	path := "/api/v1/apps/latejobs/jobs/sct_late/run"
	if rec := postWithKey(t, rt, cookie, path, "", "run-late"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing job = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	task := store.ScheduledTask{ID: "sct_late", ServiceName: "latejobs", Command: []string{"true"}, Schedule: "@yearly"}
	if err := db.SaveScheduledTask(t.Context(), task); err != nil {
		t.Fatal(err)
	}
	rec := postWithKey(t, rt, cookie, path, "", "run-late")
	if rec.Code != http.StatusAccepted || rec.Header().Get(headerIdempotentReplayed) != "" {
		t.Fatalf("retry = %d replayed %q, want a fresh 202: %s", rec.Code, rec.Header().Get(headerIdempotentReplayed), rec.Body.String())
	}
	runner.waitForCall(t)
}
