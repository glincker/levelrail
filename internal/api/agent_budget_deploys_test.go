package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var routeParam = regexp.MustCompile(`\{[^}]+\}`)

// deployCapFixture is an app plus an agent that has already used its one deploy of the day.
func deployCapFixture(t *testing.T, onExceed string) (rt *Router, db *store.DB, admin *http.Cookie, agentID, token string) {
	t.Helper()
	rt, db = newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "devapp", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "devapp", "env_dev"); err != nil {
		t.Fatal(err)
	}
	admin = loginTestSession(t, rt, db)
	created := createTestAgent(t, rt, admin)
	agentID, token = created.Agent.ID, created.Token
	// Production reach lets routes that name no app get as far as the cap.
	if err := db.SetAgentProductionApproval(ctx, agentID, "second-admin"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentBudget(ctx, agentID, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentOnExceed(ctx, agentID, onExceed); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.ConsumeAgentAction(ctx, agentID, agentBudgetDay(time.Now()), store.AgentActionDeploy, 1); err != nil || !ok {
		t.Fatalf("use up the cap = %v, %v", ok, err)
	}
	return rt, db, admin, agentID, token
}

func TestAgentDeployCapCoversEveryDeployRoute(t *testing.T) {
	rt, _, admin, _, token := deployCapFixture(t, store.AgentOnExceedRefuse)
	registered := map[string]bool{}
	for _, r := range loadRESTMutatingRoutes(t) {
		registered[r.key] = true
	}
	// Agents in operate mode are refused these before the cap is looked at.
	modeRefused := map[string]bool{
		"POST /api/v1/apps/{name}/tracing/switch":                     true,
		"POST /api/v1/projects/{id}/restore-points/{pointId}/restore": true,
		"POST /api/v1/clusters/{name}/deployments":                    true,
		"POST /api/v1/clusters/{name}/deployments/{app}/rollout/undo": true,
	}
	for _, pattern := range agentDeployRoutes {
		if !registered[pattern] {
			t.Errorf("%s is not a registered route, so its entry covers nothing", pattern)
			continue
		}
		method, path, _ := strings.Cut(strings.ReplaceAll(pattern, "{name}", "devapp"), " ")
		path = routeParam.ReplaceAllString(path, "x")
		got := gateDo(rt, method, path, token, `{}`)
		if modeRefused[pattern] {
			if got.Code != http.StatusForbidden {
				t.Errorf("agent %s = %d, want 403 from the mode", pattern, got.Code)
			}
			continue
		}
		if got.Code != http.StatusTooManyRequests || !strings.Contains(got.Body.String(), "daily cap") {
			t.Errorf("agent %s = %d %s, want 429 daily cap", pattern, got.Code, got.Body.String())
		}
		if got := apiDo(t, rt, admin, method, path, `{}`); strings.Contains(got.Body.String(), "daily cap") {
			t.Errorf("person %s = %d %s, want no agent cap", pattern, got.Code, got.Body.String())
		}
	}
	for pattern := range agentConditionalDeploys {
		if !registered[pattern] {
			t.Errorf("%s is not a registered route, so its check covers nothing", pattern)
		}
	}
}

func TestAgentDeployCapCountsOnlyRequestsThatDeploy(t *testing.T) {
	rt, db, admin, _, token := deployCapFixture(t, store.AgentOnExceedRefuse)
	tests := []struct {
		name, method, path, body string
		capped                   bool
	}{
		{"new image", "PUT", "/api/v1/apps/devapp", `{"image":"img:v2","port":3000}`, true},
		{"edit a scheduled deploy", "PATCH", "/api/v1/apps/devapp/scheduled-deploys/sdep_1", `{"image":"img:v2"}`, true},
		{"image key in another case", "PUT", "/api/v1/apps/devapp", `{"IMAGE":"img:v2","port":3000}`, true},
		{"image then null", "PUT", "/api/v1/apps/devapp", `{"image":"img:v2","image":null}`, true},
		{"image with trailing data", "PUT", "/api/v1/apps/devapp", `{"image":"img:v2"} x`, true},
		{"same image", "PUT", "/api/v1/apps/devapp", `{"image":"img:v1","port":3001}`, false},
		{"no image", "PUT", "/api/v1/apps/devapp", `{"port":3002}`, false},
		{"update check", "POST", "/api/v1/apps/devapp/auto-update/check", ``, false},
		{"update apply", "POST", "/api/v1/apps/devapp/auto-update/check?apply=true", ``, true},
		{"auto update on", "PUT", "/api/v1/apps/devapp/auto-update", `{"enabled":true}`, true},
		{"auto update off", "PUT", "/api/v1/apps/devapp/auto-update", `{"enabled":false}`, false},
		{"auto rebuild on", "PUT", "/api/v1/apps/devapp/base-image/auto-rebuild", `{"enabled":true}`, true},
		{"auto rebuild off", "PUT", "/api/v1/apps/devapp/base-image/auto-rebuild", `{"enabled":false}`, false},
		{"auto rebuild window only", "PUT", "/api/v1/apps/devapp/base-image/auto-rebuild", `{"window_cron":"0 3 * * *","window_minutes":60}`, false},
		{"bulk rollback", "POST", "/api/v1/apps/bulk", `{"action":"rollback","names":["devapp"]}`, true},
		{"bulk rollback preview", "POST", "/api/v1/apps/bulk", `{"action":"rollback","names":["devapp"],"dry_run":true}`, false},
		{"bulk tag", "POST", "/api/v1/apps/bulk", `{"action":"add-tag","names":["devapp"],"value":"x"}`, false},
		{"template upgrades preview", "POST", "/api/v1/template-upgrades/bulk", `{}`, false},
		{"template upgrades", "POST", "/api/v1/template-upgrades/bulk", `{"dry_run":false}`, true},
		{"project plan", "POST", "/api/v1/projects/p1/deploy", ``, false},
		{"project deploy", "POST", "/api/v1/projects/p1/deploy", `{"apply":true}`, true},
		{"project rollback", "POST", "/api/v1/projects/p1/rollback", `{"apply":true}`, true},
		{"undo promotion preview", "POST", "/api/v1/environments/env_dev/promotions/x/undo", `{"dry_run":true}`, false},
		{"undo promotion", "POST", "/api/v1/environments/env_dev/promotions/x/undo", ``, true},
		{"bundle import preview", "POST", "/api/v1/apps/import-bundle?deploy=true&dry_run=true", ``, false},
		{"repo import", "POST", "/api/v1/imports/repo/apply", `{"packages":[{"name":"a"}]}`, false},
		{"repo import preview", "POST", "/api/v1/imports/repo/apply", `{"dry_run":true,"packages":[{"name":"a","deploy":true}]}`, false},
		{"repo import deploy", "POST", "/api/v1/imports/repo/apply", `{"packages":[{"name":"a"},{"name":"b","deploy":true}]}`, true},
		{"static site", "POST", "/api/v1/static-sites", `{"name":"docs"}`, false},
		{"static site deploy", "POST", "/api/v1/static-sites", `{"name":"docs2","deploy":true}`, true},
		{"preview from an image", "POST", "/api/v1/apps/devapp/previews", `{"pr_number":7,"image":"img:v2"}`, true},
		{"preview redeploy", "POST", "/api/v1/apps/devapp/previews/7/redeploy", ``, true},
		{"bundle import deploy", "POST", "/api/v1/apps/import-bundle?deploy=true", ``, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The person's request in an earlier case may have changed the image.
			if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "devapp", Image: "img:v1", Port: 3000}); err != nil {
				t.Fatal(err)
			}
			got := gateDo(rt, tc.method, tc.path, token, tc.body)
			if capped := got.Code == http.StatusTooManyRequests; capped != tc.capped {
				t.Fatalf("agent = %d %s, want capped %v", got.Code, got.Body.String(), tc.capped)
			}
			if got := apiDo(t, rt, admin, tc.method, tc.path, tc.body); strings.Contains(got.Body.String(), "daily cap") {
				t.Fatalf("person = %d %s, want no agent cap", got.Code, got.Body.String())
			}
		})
	}
}

func TestAgentCapPassesTheBodyOnToTheHandler(t *testing.T) {
	rt, db, _, agentID, token := deployCapFixture(t, store.AgentOnExceedRefuse)
	ctx := context.Background()
	if err := db.SetAgentBudget(ctx, agentID, 2, 0); err != nil {
		t.Fatal(err)
	}
	if got := gateDo(rt, "PUT", "/api/v1/apps/devapp", token, `{"image":"img:v2","port":3000}`); got.Code != http.StatusOK {
		t.Fatalf("update under the cap = %d %s", got.Code, got.Body.String())
	}
	if svc, err := db.GetDesiredService(ctx, "devapp"); err != nil || svc.Image != "img:v2" {
		t.Fatalf("app = %+v, %v, want img:v2", svc, err)
	}
	b, err := db.GetAgentBudget(ctx, agentID, agentBudgetDay(time.Now()))
	if err != nil || b.UsedDeploys != 2 {
		t.Fatalf("budget = %+v, %v, want 2 used", b, err)
	}
}

func TestLoopbackReportsAHeldRequestAsNotApplied(t *testing.T) {
	rt, _, _, _, token := deployCapFixture(t, store.AgentOnExceedHold)
	orig := bearerRequest(http.MethodPost, "/api/v1/apply", "", token)
	do := &loopbackDoer{h: rt.Handler(), orig: orig}
	err := do.Do(context.Background(), http.MethodPut, "/api/v1/apps/devapp", map[string]any{"image": "img:v2", "port": 3000}, nil)
	if err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("held inner request = %v, want an error naming the approval", err)
	}
}

func TestAgentDeployCapCountsPipelinesThatDeploy(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.DiscardHandler), testBrand(), db, WithPipelines(db, nil))
	ctx := context.Background()
	const testOnly = "version: 1\njobs:\n  a:\n    steps:\n      - run: make test\n"
	const deploys = "version: 1\njobs:\n  a:\n    steps:\n      - run: make test\n      - uses: deploy\n"
	now := time.Now()
	for owner, prefix := range map[string]string{
		"web": "/api/v1/apps/{name}/pipeline", store.ProjectPipelineOwner("p1"): "/api/v1/projects/{id}/scoped-pipeline", store.InstancePipelineOwner(): "/api/v1/instance/pipeline",
	} {
		for name, yaml := range map[string]string{"test": testOnly, "ship": deploys} {
			id := owner + "-" + name
			if _, err := db.SavePipeline(ctx, store.Pipeline{ID: id, AppName: owner, Name: name, YAML: yaml, Enabled: true, CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if _, err := db.CreatePipelineRun(ctx, store.PipelineRun{ID: "run-" + id, PipelineID: id, AppName: owner, TriggerKind: "manual", Definition: yaml, CreatedAt: now}); err != nil {
				t.Fatal(err)
			}
			runParam := "{rid}"
			routes := []string{"s/{pname}/runs"}
			if owner == "web" {
				runParam = "{id}"
				routes = append(routes, "s/{pname}/webhook/deliveries/{did}/replay", "-runs/{id}/fixes/apply")
			}
			routes = append(routes, "-runs/"+runParam+"/rerun", "-runs/"+runParam+"/jobs/{key}/retry")
			for _, route := range routes {
				pattern := "POST " + prefix + route
				r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"rerun":true}`))
				r.Pattern = pattern
				r.SetPathValue("pname", name)
				r.SetPathValue("name", "web")
				r.SetPathValue("id", "p1")
				r.SetPathValue(strings.Trim(runParam, "{}"), "run-"+id)
				want := ""
				if name == "ship" {
					want = store.AgentActionDeploy
				}
				if got, err := rt.agentRequestKind(ctx, agentRequest{Method: http.MethodPost, Pattern: pattern}, r); err != nil || got != want {
					t.Errorf("%s of %s = %q, %v, want %q", pattern, id, got, err, want)
				}
			}
		}
	}
}

func TestHeldRequestHashCoversTheComposeEnv(t *testing.T) {
	rt, _ := newTestRouter(t)
	hash := func(env map[string]string) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/compose", strings.NewReader("services: {}"))
		if env != nil {
			r = r.WithContext(context.WithValue(r.Context(), iacComposeKey{}, iacComposeInput{env: env}))
		}
		h, err := rt.heldRequestHash(r)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	approved := hash(map[string]string{"A": "1", "B": "2"})
	if hash(map[string]string{"B": "2", "A": "1"}) != approved {
		t.Fatal("the same env must match its approval")
	}
	if hash(map[string]string{"A": "1", "B": "3"}) == approved || hash(nil) == approved {
		t.Fatal("a changed env must not reuse the approval")
	}
}
