package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestTriggerBackupDiskFullHidesDataDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("APP_DATA_DIR", dir)
	t.Setenv("APP_MIN_BACKUP_DISK_MB", "999999999")
	rt, db := newTestRouterWithBackupRunner(t, newFakeBackupRunner())
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	seedBackupTargetForAPI(t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/backups", `{"target_id":"bkt_test1"}`))
	body := rec.Body.String()
	if rec.Code != http.StatusInsufficientStorage {
		t.Fatalf("status = %d, body = %s", rec.Code, body)
	}
	if strings.Contains(body, dir) || !strings.Contains(body, "try again") {
		t.Errorf("body = %s, want a next step and no data directory", body)
	}
}
