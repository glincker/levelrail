package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
)

type preRestoreRunner struct{ result chan error }

func (p preRestoreRunner) RunRestore(ctx context.Context, _, _, _, _, _ string) error {
	err := backup.RunPreRestore(ctx)
	p.result <- err
	return err
}

func TestHandleTriggerRestore_SafetyBackup(t *testing.T) {
	db := openTestDB(t)
	runner := newFakeBackupRunner()
	restore := preRestoreRunner{result: make(chan error, 1)}
	rt := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testBrand(), db, WithBackupRunner(runner), WithRestoreRunner(restore))
	cookie := loginTestSession(t, rt, db)
	seedRedisDatabaseForTest(t, db)
	seedBackupTargetForAPI(t, db)
	seedSucceededBackupForAPI(t, db, "main")
	post := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/restore", `{"backup_id":"bkh_1","safety_backup":true}`))
		return rec.Code
	}

	if code := post(); code != http.StatusBadRequest {
		t.Fatalf("without saved storage: status = %d, want %d", code, http.StatusBadRequest)
	}
	if err := db.SetDatabaseBackupSchedule(context.Background(), "main", "bkt_test1", "", 0, 0); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
	}
	if code := post(); code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", code, http.StatusAccepted)
	}
	if call := runner.awaitCall(t); call.databaseName != "main" || call.targetID != "bkt_test1" {
		t.Errorf("safety backup call = %+v", call)
	}
	select {
	case err := <-restore.result:
		if err != nil {
			t.Errorf("pre restore step error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("restore did not run")
	}
}
