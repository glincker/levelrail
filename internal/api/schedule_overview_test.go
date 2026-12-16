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
