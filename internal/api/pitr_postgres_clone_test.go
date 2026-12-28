package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

type fakePITRCloneRunner struct {
	*fakePITRRestoreRunner
	cloned chan [2]string
}

func (f *fakePITRCloneRunner) RunPITRCloneRestore(_ context.Context, _, source, newName, _, _, _ string, _ time.Time) error {
	f.cloned <- [2]string{source, newName}
	return nil
}

func TestHandleTriggerPITRRestore_PostgresRestoreAs(t *testing.T) {
	runner := &fakePITRCloneRunner{newFakePITRRestoreRunner(), make(chan [2]string, 1)}
	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)
	if err := db.SetDatabasePITR(context.Background(), "main", true, "2026-01-01T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR() error = %v", err)
	}
	seedBaseBackup(t, db, "bkt_x", "main", "b1", "2026-01-01T00:00:00Z")

	post := func(restoreAs string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/pitr-restore",
			`{"base_backup_id":"b1","target_time":"2026-01-01T00:00:00Z","restore_as":"`+restoreAs+`"}`))
		return rec.Code
	}
	if got := post("main"); got != http.StatusBadRequest {
		t.Fatalf("same name status = %d", got)
	}
	if got := post("main-copy"); got != http.StatusAccepted {
		t.Fatalf("restore_as status = %d", got)
	}
	select {
	case c := <-runner.cloned:
		if c != [2]string{"main", "main-copy"} {
			t.Errorf("cloned = %v", c)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("clone runner not called")
	}
	created, err := db.GetDesiredDatabase(context.Background(), "main-copy")
	if err != nil || !created.Suspended {
		t.Fatalf("new database = %+v, err = %v, want it created suspended", created, err)
	}
	if got := post("main-copy"); got != http.StatusConflict {
		t.Errorf("existing target status = %d", got)
	}
	if len(runner.calls) != 0 {
		t.Error("in place restore ran")
	}
}

func TestHandleGetPITRStatus_PostgresReportsBothRestoreModes(t *testing.T) {
	runner := &fakePITRCloneRunner{newFakePITRRestoreRunner(), make(chan [2]string, 1)}
	rt, db := newTestRouterWithPITR(t, nil, runner)
	cookie := loginTestSession(t, rt, db)
	seedPostgresDatabaseForAPI(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/main/pitr", ``))
	var got pitrStatusResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode status %d: %v", rec.Code, err)
	}
	want := []string{pitrRestoreModeInPlace, pitrRestoreModeNewDatabase}
	if got.RestoreMode != pitrRestoreModeInPlace || !slices.Equal(got.RestoreModes, want) {
		t.Fatalf("modes = %q %v, want %v", got.RestoreMode, got.RestoreModes, want)
	}
}
