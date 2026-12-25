package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestManualBackupAndRestoreRespectDatabaseState(t *testing.T) {
	rt, db := newTestRouterWithBackupRunner(t, newFakeBackupRunner())
	rt.restoreRunner = noopRestoreRunner{}
	cookie := loginTestSession(t, rt, db)
	seedBackupTargetForAPI(t, db)
	seedRedisDatabaseForTest(t, db)
	post := func(path, body string) (int, string) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
		return rec.Code, rec.Body.String()
	}

	clearBusy := backup.MarkImport(backup.DatabaseBusyKey("main"))
	code, body := post("/api/v1/databases/main/backups", `{"target_id":"bkt_test1"}`)
	clearBusy()
	if code != http.StatusConflict || !strings.Contains(body, "take the backup when it finishes") {
		t.Fatalf("backup during a restore = %d %s, want 409", code, body)
	}

	if err := db.StartMajorUpgrade(context.Background(), store.MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: "2026-10-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	code, body = post("/api/v1/databases/main/restore", `{"backup_id":"bkh_x"}`)
	if code != http.StatusConflict || !strings.Contains(body, databaseUpgradingMessage) {
		t.Fatalf("restore during a major upgrade = %d %s, want 409", code, body)
	}

	if err := db.UpdateDatabaseSuspended(context.Background(), "main", true); err != nil {
		t.Fatal(err)
	}
	code, body = post("/api/v1/databases/main/restore", `{"backup_id":"bkh_x"}`)
	if code != http.StatusConflict || !strings.Contains(body, "start it before restoring") {
		t.Fatalf("restore into a stopped database = %d %s, want 409", code, body)
	}
}
