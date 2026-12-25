package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestSleepBulkRoutes(t *testing.T) {
	cases := []struct{ action, kind, ability, pattern string }{
		{sleepActionSleep, bulkKindApp, AbilityDeploy, "POST /api/v1/apps/{name}/sleep/now"},
		{sleepActionSleep, bulkKindDatabase, AbilityWriteSensitive, "POST /api/v1/databases/{name}/sleep/now"},
		{sleepActionWake, bulkKindApp, AbilityDeploy, "POST /api/v1/apps/{name}/sleep/wake"},
		{sleepActionWake, bulkKindDatabase, AbilityDeploy, "POST /api/v1/databases/{name}/sleep/wake"},
	}
	for _, c := range cases {
		ability, pattern := bulkRoute(c.action, c.kind)
		if ability != c.ability || pattern != c.pattern {
			t.Errorf("%s %s = %s %s", c.action, c.kind, ability, pattern)
		}
	}
}

func TestSleepBulkRunSkipsAppsOfAFailedDatabase(t *testing.T) {
	plan := sleepBulkPlan{Action: sleepActionWake, Items: []sleepBulkItem{
		{Kind: bulkKindDatabase, Name: "db", Wave: 1, Status: bulkReady, allDependents: []string{"web"}},
		{Kind: bulkKindApp, Name: "other", Wave: 2, Status: bulkReady},
		{Kind: bulkKindApp, Name: "web", Wave: 2, Status: bulkReady},
	}}
	var ran []string
	(&Router{}).runSleepPlan(context.Background(), &plan, func(_ context.Context, it sleepBulkItem) error {
		ran = append(ran, it.Name)
		if it.Name == "db" {
			return errors.New("boom")
		}
		return nil
	})
	if len(ran) != 2 || ran[1] != "other" {
		t.Fatalf("ran = %v", ran)
	}
	if plan.Items[0].Status != bulkFailed || plan.Items[2].Status != bulkSkipped {
		t.Fatalf("items = %+v", plan.Items)
	}
}

func TestSleepBulkPlanApplyAndAuthz(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx", Domains: []string{"web.example.com"}, Env: map[string]string{"URL": "postgres://db-main:5432/x"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleepIdle(ctx, "web", 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	deployer := storeUserWithAbilitiesForTest(t, db, "deploy@example.com", []string{AbilityRead, AbilityDeploy})
	operator := storeUserWithAbilitiesForTest(t, db, "operate@example.com", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive})
	call := func(userID, path string) map[string]string {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, userID), http.MethodPost, path, `{"action":"sleep","apps":["web","nope"],"databases":["main"]}`))
		var plan sleepBulkPlan
		if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
		out := map[string]string{}
		for _, it := range plan.Items {
			out[it.Name] = it.Status
		}
		if plan.Items[len(plan.Items)-1].Name != "main" {
			t.Fatalf("databases must sleep last: %+v", plan.Items)
		}
		return out
	}
	if got := call(deployer.ID, "/api/v1/sleep/bulk/plan"); got["main"] != bulkDenied || got["web"] != bulkReady || got["nope"] != bulkNotFound {
		t.Fatalf("deployer plan = %v", got)
	}
	if got := call(operator.ID, "/api/v1/sleep/bulk/plan"); got["main"] != bulkReady {
		t.Fatalf("operator plan = %v", got)
	}
	if got := call(operator.ID, "/api/v1/sleep/bulk"); got["web"] != bulkDone || got["main"] != bulkDone {
		t.Fatalf("apply = %v", got)
	}
}

func TestSleepBulkAgentStaysInItsProjects(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	otherProjectApp(t, db, "other")
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteScope, `"projects"`)
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["proj_global"]`)
	actor, err := rt.requestSleepActor(bearerRequest(http.MethodPost, "/api/v1/sleep/bulk", "", token))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"devapp": true, "other": false} {
		it := sleepBulkItem{Kind: bulkKindApp, Name: name}
		ok, err := rt.authorizeBulkItem(t.Context(), actor, sleepActionSleep, &it)
		if err != nil || ok != want {
			t.Errorf("%s allowed = %v %v, want %v", name, ok, err, want)
		}
		if !want && (it.Status != bulkDenied || it.Reasons[0].Detail != msgAgentOutOfScope) {
			t.Errorf("%s = %+v, want denied as out of scope", name, it)
		}
	}
}
