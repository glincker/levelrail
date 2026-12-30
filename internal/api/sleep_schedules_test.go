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

func TestSleepScheduleDueUsesTimezone(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip("no timezone data")
	}
	s := store.SleepSchedule{SleepCron: "0 20 * * *", WakeCron: "0 7 * * *"}
	at := func(h, m int) time.Time { return time.Date(2026, 1, 15, h, m, 0, 0, time.UTC) }
	if got := dueSleepAction(s, loc, at(18, 59), at(19, 1)); got != sleepActionSleep {
		t.Fatalf("20:00 Berlin = %q", got)
	}
	if got := dueSleepAction(s, loc, at(19, 59), at(20, 1)); got != "" {
		t.Fatalf("20:00 UTC = %q", got)
	}
}

func TestSleepScheduleRunsAsCreatorAndLeavesStoppedAlone(t *testing.T) {
	t.Setenv("APP_SLEEP_BULK_READY_WAIT_SECONDS", "1")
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
	body := `{"name":"nights","sleep_cron":"0 20 * * *","wake_cron":"0 7 * * *","apps":["web"],"databases":["main"],"enabled":true}`
	create := func(userID string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, userID), http.MethodPost, "/api/v1/sleep/schedules", body))
		if rec.Code != want {
			t.Fatalf("create = %d %s, want %d", rec.Code, rec.Body.String(), want)
		}
	}
	create(deployer.ID, http.StatusForbidden)
	create(operator.ID, http.StatusCreated)
	list, err := db.ListSleepSchedules(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %v %v", list, err)
	}
	s := list[0]
	if got := rt.runSleepSchedule(ctx, s, sleepActionSleep); got != "sleep: web done, main done" {
		t.Fatal(got)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, operator.ID), http.MethodPost, "/api/v1/apps/web/stop", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("stop = %d %s", rec.Code, rec.Body.String())
	}
	if got := rt.runSleepSchedule(ctx, s, sleepActionWake); got != "wake: main done, web skipped (stopped_by_hand)" {
		t.Fatal(got)
	}
	s.PrincipalID = deployer.ID
	if got := rt.runSleepSchedule(ctx, s, sleepActionSleep); !strings.HasPrefix(got, "sleep refused") {
		t.Fatal(got)
	}
}

func TestSleepPlanSummaryMarksFailedItems(t *testing.T) {
	item := func(name, status, code string) sleepBulkItem {
		it := sleepBulkItem{Name: name}
		it.set(status, code, "")
		return it
	}
	for _, tc := range []struct {
		name string
		item sleepBulkItem
		want string
		fail bool
	}{
		{"failed", item("web", bulkFailed, "start_failed"), "wake failed: db done, web failed (start_failed)", true},
		{"database did not wake", item("web", bulkSkipped, bulkReasonDatabaseNotReady), "wake failed: db done, web skipped (database_not_ready)", true},
		{"stopped by hand", item("web", bulkSkipped, "stopped_by_hand"), "wake: db done, web skipped (stopped_by_hand)", false},
		{"name says failed", item("wake-failed", bulkDone, ""), "wake: db done, wake-failed done", false},
	} {
		got := sleepPlanSummary(sleepActionWake, sleepBulkPlan{Items: []sleepBulkItem{item("db", bulkDone, ""), tc.item}})
		if got != tc.want || sleepRunFailed(got) != tc.fail || sleepRunFailed(sleepRunNowPrefix+got) != tc.fail {
			t.Errorf("%s: got %q, failed %v", tc.name, got, sleepRunFailed(got))
		}
	}
}
