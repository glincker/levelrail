package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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
