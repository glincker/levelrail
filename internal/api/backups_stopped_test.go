package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandleTriggerBackup_StoppedDatabase(t *testing.T) {
	runner := newFakeBackupRunner()
	rt, db := newTestRouterWithBackupRunner(t, runner)
	cookie := loginTestSession(t, rt, db)
	seedBackupTargetForAPI(t, db)
	seedRedisDatabaseForTest(t, db)
	if err := db.UpdateDatabaseSuspended(context.Background(), "main", true); err != nil {
		t.Fatalf("suspend: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/backups", `{"target_id":"bkt_test1"}`))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "database is stopped") {
		t.Fatalf("status = %d, body = %s, want 409 naming the stopped database", rec.Code, rec.Body.String())
	}
}
