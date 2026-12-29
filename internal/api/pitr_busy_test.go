package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
)

type heldPITRRestoreRunner struct {
	*fakePITRRestoreRunner
	finish chan struct{}
}

func (h heldPITRRestoreRunner) RunPITRRestore(context.Context, string, string, string, string, string, time.Time) error {
	<-h.finish
	return h.runErr
}

func TestHandleTriggerPITRRestore_HoldsBusyMarkUntilRunEnds(t *testing.T) {
	for _, tt := range []struct {
		name   string
		runErr error
	}{
		{"run succeeds", nil},
		{"run fails", errors.New("restore failed")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFakePITRRestoreRunner()
			fake.runErr = tt.runErr
			runner := heldPITRRestoreRunner{fakePITRRestoreRunner: fake, finish: make(chan struct{})}
			rt, db := newTestRouterWithPITR(t, nil, runner)
			cookie := loginTestSession(t, rt, db)
			seedPostgresDatabaseForAPI(t, db)
			if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-08-14T00:00:00Z"); err != nil {
				t.Fatal(err)
			}
			seedBaseBackup(t, db, "bkt_x", "main", "bbh_1", "2026-08-14T00:00:00Z")
			post := func() int {
				rec := httptest.NewRecorder()
				rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore",
					`{"base_backup_id":"bbh_1","target_time":"2026-08-14T03:00:00Z"}`))
				return rec.Code
			}
			key := backup.DatabaseBusyKey("main")

			clearBusy, free := backup.TryMarkImport(key)
			if !free {
				t.Fatal("database already marked busy")
			}
			if code := post(); code != http.StatusConflict {
				t.Errorf("busy: status = %d, want 409", code)
			}
			clearBusy()

			endBackup, claimed := backup.TryClaimBackup("main")
			if !claimed {
				t.Fatal("database still marked busy")
			}
			if code := post(); code != http.StatusConflict {
				t.Errorf("backup running: status = %d, want 409", code)
			}
			endBackup()

			// A refused request must have released the restore lock.
			if code := post(); code != http.StatusAccepted {
				t.Fatalf("free: status = %d, want 202", code)
			}
			if backup.CheckNoImport(key) == nil {
				t.Error("database not marked busy while the restore runs")
			}
			close(runner.finish)
			for deadline := time.Now().Add(5 * time.Second); backup.CheckNoImport(key) != nil; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("busy mark never cleared")
				}
			}
		})
	}
}
