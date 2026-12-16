package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSleepScheduleActions(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx", Domains: []string{"web.example.com"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleepIdle(ctx, "web", 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	operator := storeUserWithAbilitiesForTest(t, db, "operate@example.com", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive})
	deployer := storeUserWithAbilitiesForTest(t, db, "deploy@example.com", []string{AbilityRead, AbilityDeploy})
	call := func(userID, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, userID), method, path, body))
		return rec
	}
	if rec := call(operator.ID, http.MethodPost, "/api/v1/sleep/schedules", `{"name":"nights","sleep_cron":"0 20 * * *","wake_cron":"0 7 * * *","apps":["web"],"databases":["main"]}`); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	list, err := db.ListSleepSchedules(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v %v", list, err)
	}
	base := "/api/v1/sleep/schedules/" + list[0].ID

	// The edit rebinds the owner, and a target the editor cannot sleep is refused.
	if rec := call(deployer.ID, http.MethodPatch, base, `{"name":"evenings"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("edit with a database the editor cannot sleep = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(deployer.ID, http.MethodPatch, base, `{"databases":[],"name":"evenings"}`); rec.Code != http.StatusOK {
		t.Fatalf("edit = %d %s", rec.Code, rec.Body.String())
	}
	got, _ := db.ListSleepSchedules(ctx)
	if got[0].PrincipalID != deployer.ID || got[0].Name != "evenings" || len(got[0].Databases) != 0 {
		t.Fatalf("edit did not rebind or apply: %+v", got[0])
	}

	// A paused schedule never runs, and resume does not replay what fell due while paused.
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	every := store.SleepSchedule{ID: "slp_every", Name: "every", Timezone: "UTC", SleepCron: "* * * * *", Apps: []string{"web"}, PrincipalType: got[0].PrincipalType, PrincipalID: operator.ID, CheckedAt: past, Created: past}
	every.Enabled = true
	if err := db.CreateSleepSchedule(ctx, every); err != nil {
		t.Fatal(err)
	}
	every.Name = "paused"
	every.ID = "slp_paused"
	every.Enabled = false
	if err := db.CreateSleepSchedule(ctx, every); err != nil {
		t.Fatal(err)
	}
	rt.sleepScheduleTick(ctx, time.Now())
	byName := func(name string) store.SleepSchedule {
		all, _ := db.ListSleepSchedules(ctx)
		for _, s := range all {
			if s.Name == name {
				return s
			}
		}
		t.Fatalf("schedule %q missing", name)
		return store.SleepSchedule{}
	}
	if byName("every").LastRunAt == "" {
		t.Fatal("an enabled due schedule should have run")
	}
	if byName("paused").LastRunAt != "" {
		t.Fatal("a paused schedule ran")
	}
	if rec := call(operator.ID, http.MethodPost, "/api/v1/sleep/schedules/slp_paused/resume", ""); rec.Code != http.StatusOK {
		t.Fatalf("resume = %d %s", rec.Code, rec.Body.String())
	}
	rt.sleepScheduleTick(ctx, time.Now())
	if r := byName("paused"); !r.Enabled || r.LastRunAt != "" {
		t.Fatalf("resume replayed a missed run: %+v", r)
	}

	// Run now uses the caller's rights, not the creator's.
	if rec := call(operator.ID, http.MethodPatch, base, `{"databases":["main"]}`); rec.Code != http.StatusOK {
		t.Fatalf("operator edit = %d %s", rec.Code, rec.Body.String())
	}
	if rec := call(deployer.ID, http.MethodPost, base+"/run", `{"action":"sleep"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("run without rights on the database = %d %s", rec.Code, rec.Body.String())
	}
	rec := call(operator.ID, http.MethodPost, base+"/run", `{"action":"sleep"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "run now: sleep:") {
		t.Fatalf("run = %d %s", rec.Code, rec.Body.String())
	}
}
