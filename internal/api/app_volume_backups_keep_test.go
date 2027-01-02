package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleSetVolumeBackupSchedule_KeepRetention(t *testing.T) {
	t.Setenv("APP_BACKUP_SCHEDULE_RETAIN_DEFAULT", "9")
	rt, db := newTestRouterWithVolumeBackupRunner(t, newFakeVolumeBackupRunner())
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	seedBackupTargetForAPI(t, db)

	for _, tt := range []struct {
		body string
		want int
	}{
		{`{"target_id":"bkt_test1","schedule":"0 3 * * *","keep_retention":true}`, 0},
		{`{"target_id":"bkt_test1","schedule":"0 4 * * *"}`, 9},
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/volumes/data/backup-schedule", tt.body))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		cfg, err := db.GetServiceVolumeBackupSchedule(context.Background(), "web", "data")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.BackupRetain != tt.want {
			t.Errorf("%s: retain = %d, want %d", tt.body, cfg.BackupRetain, tt.want)
		}
	}
}
