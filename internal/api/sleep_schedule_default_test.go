package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSleepScheduleEnabledByDefault(t *testing.T) {
	rt, db := newTestRouter(t)
	seedSleepingApp(t, db, "web")
	user := storeUserWithAbilitiesForTest(t, db, "operate@example.com", []string{AbilityRead, AbilityDeploy})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, user.ID), http.MethodPost, "/api/v1/sleep/schedules", `{"name":"mornings","wake_cron":"0 7 * * *","apps":["web"]}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	list, err := db.ListSleepSchedules(context.Background())
	if err != nil || len(list) != 1 || !list[0].Enabled {
		t.Fatalf("list = %+v %v, want enabled", list, err)
	}
}
