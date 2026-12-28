package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func TestReleaseGroupRollbackPassesTheDeployGates(t *testing.T) {
	const path = "/api/v1/release-groups/both/runs/run1/rollback"
	for name, tc := range map[string]struct {
		setup func(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie)
		want  string
	}{
		"protected environment": {func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			seedProtectedDeployFixture(t, db)
		}, "protected environment"},
		"freeze": {func(t *testing.T, rt *Router, _ *store.DB, cookie *http.Cookie) {
			if rec := apiDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/web/deploy-freeze", alwaysFrozen()); rec.Code != http.StatusOK {
				t.Fatalf("freeze = %d %s", rec.Code, rec.Body.String())
			}
		}, "deploy freeze"},
		"newer image": {func(t *testing.T, _ *Router, db *store.DB, _ *http.Cookie) {
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "nginx:3", Port: 80}); err != nil {
				t.Fatal(err)
			}
		}, "deployed again"},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, cookie := newSafetyRouter(t, nil)
			ctx := context.Background()
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:2", Port: 80}); err != nil {
				t.Fatal(err)
			}
			if err := db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "both", Apps: []string{"web"}}); err != nil {
				t.Fatal(err)
			}
			steps := `[{"app":"web","image":"nginx:2","previous_image":"nginx:1","deployed_image":"nginx:2","status":"` + deploy.GroupHealthy + `"}]`
			if err := db.SaveReleaseGroupRun(ctx, store.ReleaseGroupRun{ID: "run1", Group: "both", Status: "succeeded", Steps: steps, CreatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, rt, db, cookie)
			before, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			rec := apiDo(t, rt, cookie, http.MethodPost, path, `{"confirm":"both"}`)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("rollback = %d %s", rec.Code, rec.Body.String())
			}
			if after, err := db.GetDesiredService(ctx, "web"); err != nil || after.Image != before.Image {
				t.Fatalf("image = %v, %v", after, err)
			}
		})
	}
}

func TestReleaseGroupHoldsAgentsToEveryAppsEnvironment(t *testing.T) {
	rt, db, tokens := gateFixture(t, store.AIControlModeOperate, []string{"dev"})
	ctx := context.Background()
	const base = "/api/v1/release-groups/"
	agent, person := tokens["agent-write"], tokens["human-root"]
	if rec := gateDo(rt, http.MethodPut, base+"dev", agent, `{"apps":["devapp"]}`); rec.Code != http.StatusOK {
		t.Fatalf("agent on its own environment = %d %s", rec.Code, rec.Body.String())
	}
	if rec := gateDo(rt, http.MethodPut, base+"mixed", person, `{"apps":["devapp","prodapp"]}`); rec.Code != http.StatusOK {
		t.Fatalf("person = %d %s", rec.Code, rec.Body.String())
	}
	steps := `[{"app":"prodapp","image":"img:v1","previous_image":"img:v0","deployed_image":"img:v1","status":"healthy"}]`
	if err := db.SaveReleaseGroupRun(ctx, store.ReleaseGroupRun{ID: "run1", Group: "mixed", Status: "succeeded", Steps: steps, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPut, "new", `{"apps":["devapp","prodapp"]}`},
		{http.MethodPut, "mixed", `{"apps":["devapp"]}`},
		{http.MethodPost, "mixed/runs", `{"images":{"prodapp":"img:v2"}}`},
		{http.MethodPost, "mixed/runs/run1/rollback", `{}`},
		{http.MethodPost, "mixed/runs/run1/cancel", `{}`},
		{http.MethodGet, "mixed/runs/run1", ""},
		{http.MethodDelete, "mixed", ""},
	} {
		if rec := gateDo(rt, tc.method, base+tc.path, agent, tc.body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), msgAgentEnvLimit) {
			t.Errorf("agent %s %s = %d %s, want the environment refusal", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
	if rec := gateDo(rt, http.MethodGet, "/api/v1/release-groups", agent, ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "prodapp") || !strings.Contains(rec.Body.String(), "devapp") {
		t.Errorf("agent list = %d %s", rec.Code, rec.Body.String())
	}
	if svc, err := db.GetDesiredService(ctx, "prodapp"); err != nil || svc.Image != "img:v1" {
		t.Fatalf("prodapp = %+v, %v", svc, err)
	}
}

func TestReleaseGroupDeploysCountAgainstTheAgentCap(t *testing.T) {
	for _, pattern := range []string{"POST /api/v1/release-groups/{name}/runs", "POST /api/v1/release-groups/{name}/runs/{id}/rollback"} {
		if got := agentActionKind(agentRequest{Method: http.MethodPost, Pattern: pattern}); got != store.AgentActionDeploy {
			t.Errorf("%s counts as %q", pattern, got)
		}
	}
}

// A group can lose an app after a run, so the run's own apps decide who may see or change it.
func TestReleaseGroupRunNeedsEveryAppItTouched(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	if err := f.db.SaveReleaseGroup(ctx, store.ReleaseGroup{Name: "shop", Apps: []string{appA}, HealthTimeoutSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	steps := `[{"app":"` + appA + `","status":"healthy","image":"nginx:1","previous_image":"nginx:0"},{"app":"` + appB + `","status":"pending"}]`
	if err := f.db.SaveReleaseGroupRun(ctx, store.ReleaseGroupRun{ID: "run1", Group: "shop", Status: deploy.GroupRunWaiting, Steps: steps, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	owner := f.cookies[store.TeamRoleOwner]
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{http.MethodGet, "/shop/runs/run1", http.StatusForbidden},
		{http.MethodPost, "/shop/runs/run1/cancel", http.StatusForbidden},
		{http.MethodPost, "/shop/runs/run1/rollback", http.StatusForbidden},
		{http.MethodGet, "/shop/runs", http.StatusOK},
		{http.MethodGet, "", http.StatusOK},
	} {
		rec := apiDo(t, f.rt, owner, tc.method, "/api/v1/release-groups"+tc.path, "")
		if rec.Code != tc.code || strings.Contains(rec.Body.String(), appB) || strings.Contains(rec.Body.String(), "run1") {
			t.Errorf("%s %s = %d %s, want %d without the run", tc.method, tc.path, rec.Code, rec.Body.String(), tc.code)
		}
	}
	if run, err := f.db.GetReleaseGroupRunByID(ctx, "run1"); err != nil || run.Status != deploy.GroupRunWaiting {
		t.Fatalf("run = %+v, %v", run, err)
	}
}

// Another team's group must look like no group at all.
func TestAuthzDeny_ReleaseGroupNameHiddenFromOtherTeam(t *testing.T) {
	f := newTeamFixture(t)
	if err := f.db.SaveReleaseGroup(context.Background(), store.ReleaseGroup{Name: "theirs", Apps: []string{appB}, HealthTimeoutSeconds: 30}); err != nil {
		t.Fatal(err)
	}
	owner := f.cookies[store.TeamRoleOwner]
	for _, path := range []string{"/theirs/runs", "/theirs/runs/run1", "/absent/runs"} {
		rec := apiDo(t, f.rt, owner, http.MethodGet, "/api/v1/release-groups"+path, "")
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "release group not found") {
			t.Errorf("GET %s = %d %s, want the same 404 as a missing group", path, rec.Code, rec.Body.String())
		}
	}
}
