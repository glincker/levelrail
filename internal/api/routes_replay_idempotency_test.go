package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// conflictingIdempotency reports every key as already used by another request body.
type conflictingIdempotency struct{ IdempotencyStore }

func (conflictingIdempotency) GetIdempotencyRecord(context.Context, string, string) (store.IdempotencyRecord, bool, error) {
	return store.IdempotencyRecord{BodyHash: "other", CreatedAt: time.Now()}, true, nil
}

func TestRestoreAndRetryRoutesHonorIdempotencyKey(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	rt.idempotency = conflictingIdempotency{}
	cookie := loginTestSession(t, rt, db)
	for _, path := range []string{
		"/api/v1/databases/main/restore",
		"/api/v1/databases/main/pitr-restore",
		"/api/v1/databases/main/restore-table",
		"/api/v1/databases/main/restore-as-new",
		"/api/v1/apps/web/volumes/data/restore",
		"/api/v1/apps/web/volumes/data/restore-as-new",
		"/api/v1/apps/web/volumes/data/restore-to",
		"/api/v1/apps/web/restore-to-node",
		"/api/v1/apps/web/compose-db-services/db/backups/r1/restore",
		"/api/v1/projects/p1/restore-points/x/restore",
		"/api/v1/apps/web/builds/b1/retry",
		"/api/v1/apps/web/pipelines/ci/runs",
		"/api/v1/apps/web/pipeline-runs/r1/rerun",
		"/api/v1/apps/web/pipeline-runs/r1/jobs/build/retry",
		"/api/v1/instance/pipelines/ci/runs",
		"/api/v1/instance/pipeline-runs/r1/rerun",
		"/api/v1/instance/pipeline-runs/r1/jobs/build/retry",
		"/api/v1/projects/p1/scoped-pipelines/ci/runs",
		"/api/v1/projects/p1/scoped-pipeline-runs/r1/rerun",
		"/api/v1/projects/p1/scoped-pipeline-runs/r1/jobs/build/retry",
		"/api/v1/apps/web/jobs/t1/runs/r1/rerun",
		"/api/v1/apps/web/scheduled-tasks/t1/runs/r1/rerun",
		"/api/v1/function-invocations/i1/retry",
		"/api/v1/notification-channels/c1/deliveries/d1/retry",
	} {
		rec := postWithKey(t, rt, cookie, path, "{}", "k1")
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("POST %s = %d %s, want 422 from the idempotency wrapper", path, rec.Code, rec.Body.String())
		}
	}
}

// unreadableIdempotency cannot say whether a key was used before.
type unreadableIdempotency struct{ IdempotencyStore }

func (unreadableIdempotency) GetIdempotencyRecord(context.Context, string, string) (store.IdempotencyRecord, bool, error) {
	return store.IdempotencyRecord{}, false, errors.New("disk I/O error")
}

func TestInPlaceRestoresRefuseWhenTheKeyCannotBeChecked(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredDatabase(t.Context(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	rt.idempotency = unreadableIdempotency{}
	cookie := loginTestSession(t, rt, db)
	for _, path := range []string{
		"/api/v1/databases/main/restore",
		"/api/v1/databases/main/pitr-restore",
		"/api/v1/databases/main/restore-table",
		"/api/v1/apps/web/volumes/data/restore",
		"/api/v1/apps/web/compose-db-services/db/backups/r1/restore",
		"/api/v1/projects/p1/restore-points/x/restore",
		"/api/v1/apps/web/deploys/d1/rollback-with-data",
	} {
		rec := postWithKey(t, rt, cookie, path, "{}", "k1")
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("POST %s = %d %s, want 503 because the key could not be checked", path, rec.Code, rec.Body.String())
		}
	}
}

func TestIdempotency_JobAppNotFoundIsNotReplayed(t *testing.T) {
	runner := oneShotCountingRunner{fakeScheduledTaskRunner: newFakeScheduledTaskRunner(), attempts: make(chan struct{}, 8)}
	rt, db := newTestRouterWithScheduledTaskRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	const path, body = "/api/v1/jobs/runs", `{"app":"latejobs","command":["true"]}`
	if rec := postWithKey(t, rt, cookie, path, body, "retry-1"); rec.Code != http.StatusNotFound {
		t.Fatalf("missing app = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	seedScheduledTaskApp(t, db, "latejobs")
	if rec := postWithKey(t, rt, cookie, path, body, "retry-1"); rec.Code != http.StatusAccepted {
		t.Fatalf("retry = %d, want a fresh 202: %s", rec.Code, rec.Body.String())
	}
	<-runner.attempts
}

func TestIdempotency_VolumeRestoreNotFoundIsNotReplayed(t *testing.T) {
	runner := newFakeVolumeRestoreRunner()
	rt, db := newTestRouterWithVolumeRestoreRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	const path, body = "/api/v1/apps/web/volumes/data/restore", `{"backup_id":"bkh_1"}`
	post := func(want int, step string) {
		t.Helper()
		if rec := postWithKey(t, rt, cookie, path, body, "retry-1"); rec.Code != want || rec.Header().Get(headerIdempotentReplayed) != "" {
			t.Fatalf("%s = %d replayed %q, want a fresh %d: %s", step, rec.Code, rec.Header().Get(headerIdempotentReplayed), want, rec.Body.String())
		}
	}
	post(http.StatusNotFound, "missing app")
	seedServiceWithVolume(t, db)
	post(http.StatusNotFound, "missing backup")
	target := seedBackupTargetForAPI(t, db)
	if err := db.StartBackupHistory(t.Context(), store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(t.Context(), "bkh_1", store.BackupStatusSucceeded, 10, "sum", "", "2026-08-14T00:01:00Z"); err != nil {
		t.Fatal(err)
	}
	post(http.StatusAccepted, "restore")
	runner.awaitCall(t)
}
