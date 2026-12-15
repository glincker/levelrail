package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestHandleGetRestoreVerification(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	target := seedBackupTargetForAPI(t, db)
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bkh_1", DatabaseName: "pg1", TargetID: target.ID, ObjectKey: "k", StartedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("seed backup: %v", err)
	}
	if err := db.StartRestoreHistory(ctx, store.RestoreHistory{ID: "rsh_1", DatabaseName: "pg1", BackupHistoryID: "bkh_1", StartedAt: "2026-08-14T00:01:00Z"}); err != nil {
		t.Fatalf("seed restore: %v", err)
	}
	if err := db.SaveRestoreVerification(ctx, store.RestoreVerification{
		RestoreHistoryID: "rsh_1", Verdict: store.RestoreVerdictPass, Reason: "ok", ChecksumState: store.RestoreChecksumMatched,
		TableCount: 4, RowEstimate: 90, DurationMS: 1200, CreatedAt: "2026-08-14T00:02:00Z",
	}); err != nil {
		t.Fatalf("seed verification: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/pg1/restores/rsh_1/verification", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got restoreVerificationResource
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Verdict != store.RestoreVerdictPass || got.TableCount != 4 || got.ChecksumState != store.RestoreChecksumMatched {
		t.Errorf("got = %+v", got)
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/databases/pg1/restores/rsh_missing/verification", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing status = %d, want 404", rec.Code)
	}
}

type fakeReverifier struct {
	noopRestoreRunner
	err error
}

func (f fakeReverifier) StartReverify(context.Context, string, string, string, string) error {
	return f.err
}

func TestHandleVerifyRestore(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	target := seedBackupTargetForAPI(t, db)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg1", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed database: %v", err)
	}
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "bkh_1", DatabaseName: "pg1", TargetID: target.ID, ObjectKey: "k", StartedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("seed backup: %v", err)
	}
	seed := func(id, kind, status string) {
		t.Helper()
		if err := db.StartRestoreHistory(ctx, store.RestoreHistory{ID: id, DatabaseName: "pg1", ResourceKind: kind, BackupHistoryID: "bkh_1", StartedAt: "2026-08-14T00:01:00Z"}); err != nil {
			t.Fatalf("seed restore %s: %v", id, err)
		}
		if status != store.BackupStatusRunning {
			if err := db.FinishRestoreHistory(ctx, id, status, "", "2026-08-14T00:02:00Z"); err != nil {
				t.Fatalf("finish restore %s: %v", id, err)
			}
		}
	}
	seed("rsh_ok", store.BackupResourceKindDatabase, store.BackupStatusSucceeded)
	seed("rsh_run", store.BackupResourceKindDatabase, store.BackupStatusRunning)
	seed("rsh_vol", store.BackupResourceKindVolume, store.BackupStatusSucceeded)

	call := func(id string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/pg1/restores/"+id+"/verify", ""))
		return rec.Code
	}
	rt.restoreRunner = fakeReverifier{}
	if got := call("rsh_ok"); got != http.StatusAccepted {
		t.Errorf("finished restore = %d, want 202", got)
	}
	if got := call("rsh_run"); got != http.StatusConflict {
		t.Errorf("running restore = %d, want 409", got)
	}
	if got := call("rsh_vol"); got != http.StatusConflict {
		t.Errorf("volume restore = %d, want 409", got)
	}
	rt.restoreRunner = fakeReverifier{err: backup.ErrReverifyBusy}
	if got := call("rsh_ok"); got != http.StatusConflict {
		t.Errorf("busy verification = %d, want 409", got)
	}
}
