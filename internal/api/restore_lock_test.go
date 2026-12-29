package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

type noopRestoreRunner struct{ RestoreRunner }

func (noopRestoreRunner) RunRestore(context.Context, string, string, string, string, string) error {
	return nil
}

func TestTriggerRestore_ConflictWhileDatabaseHeld(t *testing.T) {
	downloader := &fakeBackupDownloader{content: "dump-bytes"}
	rt, db := newTestRouterWithBackupDownloader(t, downloader)
	rt.restoreRunner = noopRestoreRunner{}
	cookie := loginTestSession(t, rt, db)
	seedBackupTargetForAPI(t, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "orders", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	seedSucceededBackupForAPI(t, db, "orders")
	post := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/orders/restore", `{"backup_id":"bkh_1"}`))
		return rec.Code
	}
	_, release, err := backup.LockRestore(context.Background(), databaseContainerName("orders"))
	if err != nil {
		t.Fatal(err)
	}
	if code := post(); code != http.StatusConflict {
		t.Errorf("held: status = %d, want 409", code)
	}
	release()
	clearBusy, free := backup.TryMarkImport(backup.DatabaseBusyKey("orders"))
	if !free {
		t.Fatal("database already marked busy")
	}
	if code := post(); code != http.StatusConflict {
		t.Errorf("busy: status = %d, want 409", code)
	}
	clearBusy()
	endBackup, claimed := backup.TryClaimBackup("orders")
	if !claimed {
		t.Fatal("database still marked busy")
	}
	if code := post(); code != http.StatusConflict {
		t.Errorf("backup running: status = %d, want 409", code)
	}
	endBackup()
	if code := post(); code != http.StatusAccepted {
		t.Errorf("free: status = %d, want 202", code)
	}
	// The accepted run releases the lock when it ends.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, again, err := backup.LockRestore(context.Background(), databaseContainerName("orders")); err == nil {
			again()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("lock never released")
		}
	}
}
