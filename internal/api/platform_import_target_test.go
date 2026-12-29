package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/platformimport/dokployextras"
)

func TestPlatformImportChosenBackupTarget(t *testing.T) {
	t.Setenv(platformimport.AllowLoopbackEnv, "true")
	src := newExtrasSourceServer(t)
	db := openTestDB(t)
	rt := NewRouter(nil, testBrand(), db, WithSecretSetter(&fakeSecretSetter{}), WithBackupSecrets(&fakeBackupSecretsSetter{}))
	cookie := loginTestSession(t, rt, db)
	target := seedBackupTargetForAPI(t, db)
	body := func(id string) string {
		return `{"platform":"dokploy","url":"` + src.URL + `","token":"` + importFixtureValue + `","allow_loopback":true,"backup_schedule_target_id":"` + id + `"}`
	}

	plan := extrasCall(t, rt, cookie, "/api/v1/imports/platform/discover", body(target.ID))
	if plan.Backups == nil || len(plan.Backups.Schedules) != 1 || plan.Backups.Schedules[0].TargetID != target.ID {
		t.Fatalf("plan = %+v", plan.Backups)
	}
	// Without an extras opt-in nothing but schedules is applied, and none for databases outside `only`.
	res := extrasCall(t, rt, cookie, "/api/v1/imports/platform/apply", strings.TrimSuffix(body(target.ID), "}")+`,"only":["none"]}`)
	if len(res.Journal) != 0 || res.Backups.Schedules[0].State != dokployextras.StateSkipped || res.Backups.Targets[0].ID != "" || res.Channels.Channels[0].ID != "" {
		t.Fatalf("apply = %+v %+v journal %+v", res.Backups, res.Channels, res.Journal)
	}
	for _, path := range []string{"/api/v1/imports/platform/discover", "/api/v1/imports/platform/apply"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body("bkt_unknown")))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s unknown target = %d %s", path, rec.Code, rec.Body.String())
		}
	}
}
