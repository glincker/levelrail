package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScheduleOverviewShowsOnlyReachableResources(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	rt.SetScheduledMaintenance(db)
	for _, name := range []string{"web", "hidden"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveScheduledTask(ctx, store.ScheduledTask{ID: "st_" + name, ServiceName: name, Name: "nightly", Command: []string{"true"},
			Schedule: "0 3 * * *", Enabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateSleepSchedule(ctx, store.SleepSchedule{ID: "slp_" + name, Name: name, Timezone: "UTC", SleepCron: "0 20 * * *",
			Apps: []string{name}, Enabled: true, PrincipalType: store.PrincipalTypeUser, PrincipalID: "u", Created: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(userID, query string) scheduleOverviewResponse {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, userID), http.MethodGet, "/api/v1/schedules"+query, ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
		}
		var out scheduleOverviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	targets := func(out scheduleOverviewResponse) []string {
		var names []string
		for _, e := range out.Items {
			names = append(names, e.Kind+":"+e.Targets[0])
		}
		slices.Sort(names)
		return slices.Compact(names)
	}

	admin := storeUserWithAbilitiesForTest(t, db, "admin@example.com", []string{AbilityRead})
	if got := targets(get(admin.ID, "")); !slices.Equal(got, []string{"sleep:hidden", "sleep:web", "task:hidden", "task:web"}) {
		t.Fatalf("unrestricted = %v", got)
	}

	runPaths := func(out scheduleOverviewResponse) []string {
		var paths []string
		for _, e := range out.Items {
			if e.RunPath != "" {
				paths = append(paths, e.RunPath)
			}
		}
		slices.Sort(paths)
		return slices.Compact(paths)
	}
	// Run now is offered only to callers who could also edit the schedule.
	if got := runPaths(get(admin.ID, "")); len(got) != 0 {
		t.Fatalf("read only run paths = %v", got)
	}
	root := storeUserWithAbilitiesForTest(t, db, "root@example.com", []string{AbilityRoot})
	want := []string{"/api/v1/apps/hidden/scheduled-tasks/st_hidden/run", "/api/v1/apps/web/scheduled-tasks/st_web/run"}
	if got := runPaths(get(root.ID, "")); !slices.Equal(got, want) {
		t.Fatalf("root run paths = %v", got)
	}

	limited := storeUserWithAbilitiesForTest(t, db, "limited@example.com", []string{AbilityRead})
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["app:hidden"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_1", "pol_deny", store.PrincipalTypeUser, limited.ID); err != nil {
		t.Fatal(err)
	}
	out := get(limited.ID, "?days=2")
	if got := targets(out); !slices.Equal(got, []string{"sleep:web", "task:web"}) {
		t.Fatalf("limited = %v", got)
	}
	if out.Days != 2 || !slices.IsSortedFunc(out.Items, func(a, b scheduleEntry) int {
		if a.At < b.At {
			return -1
		}
		if a.At > b.At {
			return 1
		}
		return 0
	}) {
		t.Fatalf("days or order wrong: %+v", out)
	}
}

func TestScheduleOverviewPipelineRuns(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPipelines(db, &fakePipelineRunner{}))
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "shop", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	const yaml = "version: 1\nname: nightly\non:\n  schedule: [\"0 3 * * *\"]\njobs:\n  test:\n    image: alpine:3\n    steps:\n      - run: \"true\"\n"
	for id, owner := range map[string]string{"app": "web", "hid": "hidden", "prj": store.ProjectPipelineOwner("p1"), "ins": store.InstancePipelineOwner()} {
		if _, err := db.SavePipeline(ctx, store.Pipeline{ID: "pl_" + id, AppName: owner, Name: id, YAML: yaml, Enabled: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	labels := func(userID string) []string {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, userID), http.MethodGet, "/api/v1/schedules?days=2", ""))
		var out scheduleOverviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(rec.Code, err)
		}
		var got []string
		for _, e := range out.Items {
			got = append(got, e.Kind+":"+e.ResourceType+":"+e.Label)
		}
		slices.Sort(got)
		return slices.Compact(got)
	}

	root := storeUserWithAbilitiesForTest(t, db, "root@example.com", []string{AbilityRoot})
	if got, want := labels(root.ID), []string{"pipeline:app:app", "pipeline:app:hid", "pipeline:instance:ins", "pipeline:project:prj"}; !slices.Equal(got, want) {
		t.Fatalf("root = %v", got)
	}
	limited := storeUserWithAbilitiesForTest(t, db, "limited@example.com", []string{AbilityRead})
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["app:hidden","project:p1"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_1", "pol_deny", store.PrincipalTypeUser, limited.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := labels(limited.ID), []string{"pipeline:app:app"}; !slices.Equal(got, want) {
		t.Fatalf("limited = %v", got)
	}
}

func TestScheduleOverviewUsesDatabaseBackupZone(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "bkt_1", Name: "t", Provider: store.BackupProviderR2, Endpoint: "https://r2.example.com", Bucket: "data", CreatedAt: "2026-06-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseBackupSchedule(ctx, "main", "bkt_1", "0 3 * * *", 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseBackupTimezone(ctx, "main", "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	b := &scheduleBuilder{now: time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC), end: time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC), perItem: 1}
	all := func(string) bool { return true }
	if err := rt.addBackupSchedules(ctx, b, db, all, all); err != nil {
		t.Fatal(err)
	}
	if len(b.items) != 1 || b.items[0].At != "2026-06-11T01:00:00Z" || b.items[0].Timezone != "Europe/Berlin" {
		t.Fatalf("items = %+v", b.items)
	}

	s := &spreadSet{rt: rt, nodeOf: map[string]string{}, fixed: map[string]bool{}, allowed: func(string, resourceRef) bool { return true }}
	if err := s.backups(ctx, db, all, all); err != nil {
		t.Fatal(err)
	}
	if len(s.entries) != 1 || s.entries[0].row.Timezone != "Europe/Berlin" || s.entries[0].loc.String() != "Europe/Berlin" {
		t.Fatalf("spread entries = %+v", s.entries)
	}
	body, ok := s.entries[0].body("5 3 * * *").(setBackupScheduleRequest)
	if !ok || body.Timezone != "Europe/Berlin" {
		t.Fatalf("applied body = %+v", body)
	}
}
