package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleSetComposeDBBackupSchedule_KeepRetention(t *testing.T) {
	t.Setenv("APP_BACKUP_SCHEDULE_RETAIN_DEFAULT", "9")
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithComposeDBBackupRunner(&fakeComposeDBRunner{}))
	cookie := loginTestSession(t, rt, db)
	seedComposeApp(t, db)
	seedBackupTargetForAPI(t, db)

	for _, tt := range []struct {
		body string
		want int
	}{
		{`{"target_id":"bkt_test1","schedule":"0 3 * * *","keep_retention":true}`, 0},
		{`{"target_id":"bkt_test1","schedule":"0 4 * * *"}`, 9},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/shop/compose-db-services/db/backup-schedule", tt.body))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		cfg, err := db.GetComposeServiceBackup(context.Background(), "shop", "db")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.BackupRetain != tt.want {
			t.Errorf("%s: retain = %d, want %d", tt.body, cfg.BackupRetain, tt.want)
		}
	}
}
