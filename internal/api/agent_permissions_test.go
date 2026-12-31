package api

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func setAgentSetting(t *testing.T, rt *Router, key, raw string) {
	t.Helper()
	if _, err := rt.RuntimeSettings().Set(context.Background(), key, json.RawMessage(raw), "test"); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

func TestAgentDestructiveNeedsOneTimeApproval(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `true`)
	stop := "/api/v1/apps/devapp/stop"

	h := holdFor(t, rt, token, stop, ``)
	svc, err := db.GetDesiredService(context.Background(), "devapp")
	if err != nil || svc.Suspended {
		t.Fatalf("held stop ran: %v %+v", err, svc)
	}
	if r := gateDo(rt, "POST", "/api/v1/deploy-approvals/"+h.ApprovalID+"/approve", token, `{}`); r.Code != http.StatusForbidden {
		t.Fatalf("agent approve = %d, want 403", r.Code)
	}
	if r := approveHold(t, rt, admin, h.ApprovalID); r.Code != http.StatusOK {
		t.Fatalf("admin approve = %d %s", r.Code, r.Body.String())
	}
	if r := gateDo(rt, "POST", stop, token, ``); r.Code >= http.StatusMultipleChoices || r.Code == http.StatusAccepted {
		t.Fatalf("approved retry = %d %s", r.Code, r.Body.String())
	}
	if next := holdFor(t, rt, token, stop, ``); next.ApprovalID == h.ApprovalID {
		t.Fatal("a grant was reused")
	}
}

func TestAgentDestructiveRefusedWithoutApprovals(t *testing.T) {
	rt, _, _, token := heldDeploySetup(t)
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `true`)
	rt.deployApprovals = nil
	if r := gateDo(rt, "DELETE", "/api/v1/apps/devapp", token, ``); r.Code != http.StatusForbidden {
		t.Fatalf("delete with nobody to ask = %d %s, want 403", r.Code, r.Body.String())
	}
}

func TestAgentProjectWriteScope(t *testing.T) {
	rt, db, admin, token := heldDeploySetup(t)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "loose", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteScope, `"projects"`)
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["proj_other"]`)

	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/apps/devapp/stop"},
		{"POST", "/api/v1/apps/loose/stop"},
		{"POST", "/api/v1/apps"},
	} {
		if r := gateDo(rt, c.method, c.path, token, `{}`); r.Code != http.StatusForbidden {
			t.Errorf("%s %s outside scope = %d, want 403", c.method, c.path, r.Code)
		}
	}
	if r := gateDo(rt, "GET", "/api/v1/apps/devapp", token, ``); r.Code != http.StatusOK {
		t.Errorf("read outside scope = %d, want 200", r.Code)
	}
	if r := gateDo(rt, "PUT", "/api/v1/settings/runtime/"+runtimesettings.KeyAgentWriteScope, token, `{"value":"all"}`); r.Code != http.StatusForbidden {
		t.Errorf("agent widened its own scope: %d", r.Code)
	}
	if r := apiDo(t, rt, admin, "POST", "/api/v1/apps/devapp/stop", ``); r.Code == http.StatusForbidden {
		t.Errorf("a person is not scoped: %s", r.Body.String())
	}
	setAgentSetting(t, rt, runtimesettings.KeyAgentWriteProjects, `["proj_global"]`)
	if r := gateDo(rt, "POST", "/api/v1/apps/devapp/stop", token, ``); r.Code == http.StatusForbidden {
		t.Errorf("in scope stop = %d %s", r.Code, r.Body.String())
	}
}

// Root node routes and previews that run without a person today. A new route must pick a side.
var agentHostUnheld = []string{
	"POST /api/v1/cleanup/{id}/preview",
	"POST /api/v1/nodes/{id}/agent-update/hold",
	"POST /api/v1/nodes/{id}/agent-update/override",
	"POST /api/v1/nodes/{id}/cert/drill",
	"POST /api/v1/nodes/{id}/cert/renew",
	"POST /api/v1/nodes/{id}/cleanup",
	"POST /api/v1/nodes/{id}/cordon",
	"POST /api/v1/nodes/{id}/failure/lost",
	"POST /api/v1/nodes/{id}/failure/resolve",
	"POST /api/v1/nodes/{id}/maintenance",
	"POST /api/v1/nodes/{id}/mesh/rejoin",
	"POST /api/v1/nodes/{id}/patch/preview",
	"POST /api/v1/nodes/{id}/release",
	"POST /api/v1/nodes/{id}/ssh-guard/allow",
	"POST /api/v1/nodes/{id}/ssh-guard/unblock",
	"POST /api/v1/nodes/{id}/ssh-host-key/accept",
	"POST /api/v1/nodes/{id}/uncordon",
	"POST /api/v1/nodes/{id}/wake",
	"PUT /api/v1/nodes/{id}/build-trust",
	"PUT /api/v1/nodes/{id}/failure-policy",
	"PUT /api/v1/nodes/{id}/guardrails",
	"PUT /api/v1/nodes/{id}/labels",
	"PUT /api/v1/nodes/{id}/os-updates",
	"PUT /api/v1/nodes/{id}/region",
	"PUT /api/v1/nodes/{id}/reservations/{purpose}",
	"PUT /api/v1/nodes/{id}/ssh-guard",
	"PUT /api/v1/nodes/{id}/taints",
	"PUT /api/v1/nodes/{id}/thresholds",
	"PUT /api/v1/nodes/{id}/wake",
	"PUT /api/v1/nodes/{id}/workloads",
	"POST /api/v1/nodes/{id}/profile/preview",
	"PUT /api/v1/nodes/{id}/transfer",
}

func TestAgentHostRoutesAreHeld(t *testing.T) {
	t.Parallel()
	prefixes := []string{"/api/v1/nodes/{id}/", "/api/v1/system/host-actions/", "/api/v1/cleanup/",
		"/api/v1/databases/{name}/index-fixes", "/api/v1/apps/{name}/volumes/{volume}/owner"}
	seen := map[string]bool{}
	for _, r := range loadMatrixRoutes(t) {
		seen[r.key()] = true
		if r.method == http.MethodGet || !slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(r.pattern, p) }) {
			continue
		}
		held := isDestructiveAgentRequest(agentRequest{Method: r.method, Pattern: r.key(), Ability: AbilityRoot})
		if exempt := slices.Contains(agentHostUnheld, r.key()); held == exempt {
			t.Errorf("%s: held %v, exempt %v; list it in agentHostRoutes, or in agentHostUnheld", r.key(), held, exempt)
		}
	}
	for _, list := range [][]string{agentHostRoutes, slices.Collect(maps.Keys(agentPreviewRoutes)), agentHostUnheld} {
		for _, key := range list {
			if !seen[key] {
				t.Errorf("%s is not a route", key)
			}
		}
	}
}

func TestAgentRootHostWritesAreHeld(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{
		"POST /api/v1/nodes/{id}/accounts/actions", "POST /api/v1/nodes/{id}/disks/{disk}/format",
		"POST /api/v1/nodes/{id}/bmc/power", "POST /api/v1/nodes/{id}/runtime-update",
		"PUT /api/v1/apps/{name}/deploy-gate", "POST /api/v1/apps/{name}/commands/{command}/run",
		"POST /api/v1/apps/{name}/sqlite-move/switch", "POST /api/v1/images/upload",
	} {
		method, _, _ := strings.Cut(pattern, " ")
		if !isDestructiveAgentRequest(agentRequest{Method: method, Pattern: pattern, Ability: AbilityDeploy}) {
			t.Errorf("%s runs without a person", pattern)
		}
	}
}

func TestAgentHostChangeIsHeldAndItsPreviewIsNot(t *testing.T) {
	rt, _, _, token := heldDeploySetup(t)
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `true`)
	rec, err := rt.lookupBearerToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	const docker = "/api/v1/system/host-actions/docker"
	for _, tc := range []struct {
		pattern, body string
		held          bool
	}{
		{"POST " + docker, `{"nofile":65536}`, false},
		{"POST " + docker, `{"dry_run":true}`, false},
		{"POST " + docker, `{"dry_run":false,"confirm":"APPLY"}`, true},
		{"POST " + docker, `not json`, true},
		{"POST /api/v1/cleanup/{id}/run", `{}`, true},
		{"PUT /api/v1/databases/{name}/ask", `{"enabled":true}`, true},
		{"POST /api/v1/nodes/{id}/disk/grow", `{"confirm":"GROW","dry_run":true}`, true},
		{"POST /api/v1/apps/{name}/volumes/{volume}/owner", `{"confirm":true}`, true},
		{"POST /api/v1/apps/{name}/jobs/{id}/runs/{run}/rerun", `{"command":["echo","hi"]}`, true},
		{"POST /api/v1/apps/{name}/scheduled-tasks/{id}/runs/{run}/rerun", ``, true},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{}`, false},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"command":"  "}`, false},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"source":"backup","boot":true}`, false},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"command":"npm run migrate"}`, true},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"COMMAND":"npm run migrate"}`, true},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `not a rehearsal`, true},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"image":"img:v0"}`, true},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"deploy_id":"dep_1"}`, true},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"skip_env":["DATABASE_URL"]}`, true},
		{"POST /api/v1/apps/{name}/migration-rehearsals", `{"database":"main","skip_env":[]}`, false},
	} {
		req := agentRequest{Method: http.MethodPost, Pattern: tc.pattern, Ability: AbilityRoot}
		r := httptest.NewRequest(http.MethodPost, docker, strings.NewReader(tc.body))
		held, verdict, err := rt.agentDestructiveHold(context.Background(), rec, req, r)
		if err != nil || held != tc.held || (held && verdict.Held == nil) {
			t.Errorf("%s %s: held %v, verdict %+v, err %v", tc.pattern, tc.body, held, verdict, err)
		}
		if left, _ := io.ReadAll(r.Body); string(left) != tc.body {
			t.Errorf("%s: the handler would read %q", tc.pattern, left)
		}
	}
}

func TestTokenConfirmHoldsDestructiveRequestsOnTheServer(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	ctx := context.Background()
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `false`)
	rec, err := rt.lookupBearerToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	req := agentRequest{Method: http.MethodDelete, Pattern: "DELETE /api/v1/apps/{name}", Ability: AbilityWrite, ResourceName: "devapp"}
	for _, required := range []bool{false, true} {
		if err := db.SetAPITokenConfirm(ctx, rec.ID, required); err != nil {
			t.Fatal(err)
		}
		held, _, err := rt.agentDestructiveHold(ctx, rec, req, httptest.NewRequest(http.MethodDelete, "/api/v1/apps/devapp", nil))
		if err != nil || held != required {
			t.Errorf("confirm %v: held %v, %v", required, held, err)
		}
	}
}

func TestAccountAndDataRoutesNeedAPerson(t *testing.T) {
	t.Parallel()
	for _, pattern := range []string{"POST /api/v1/auth/users", "PUT /api/v1/users/{id}/role", "PUT /api/v1/settings/oauth/{provider}"} {
		if agentRefusedRoutes[pattern] != msgAgentNoAccounts {
			t.Errorf("an agent may call %s", pattern)
		}
	}
	for _, pattern := range []string{"POST /api/v1/apps/{name}/exec", "POST /api/v1/apps/{name}/scheduled-tasks", "POST /api/v1/system/orphans/reap"} {
		if !isDestructiveAgentRequest(agentRequest{Method: http.MethodPost, Pattern: pattern, Ability: AbilityRoot}) {
			t.Errorf("%s runs without a person", pattern)
		}
	}
}

func TestConfirmTokenWithoutAgentNameIsHeld(t *testing.T) {
	rt, db, _, token := heldDeploySetup(t)
	ctx := context.Background()
	rec, err := rt.lookupBearerToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	rec.AgentName, rec.AgentID = "", ""
	del := func() *http.Request {
		r := httptest.NewRequest(http.MethodDelete, "/api/v1/apps/devapp", nil)
		r.Pattern = "DELETE /api/v1/apps/{name}"
		return r
	}
	for _, required := range []bool{false, true} {
		if err := db.SetAPITokenConfirm(ctx, rec.ID, required); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		if stopped := rt.aiControlRejects(w, del(), rec, AbilityWrite); stopped != required || (required && w.Code != http.StatusAccepted) {
			t.Errorf("confirm %v: stopped %v, code %d %s", required, stopped, w.Code, w.Body.String())
		}
	}
}

func TestAgentReapWithBodyDryRunIsHeld(t *testing.T) {
	rt, _, _, token := heldDeploySetup(t)
	setAgentSetting(t, rt, runtimesettings.KeyAgentDestructiveApproval, `true`)
	rec, err := rt.lookupBearerToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	const reap = "/api/v1/system/orphans/reap"
	req := agentRequest{Method: http.MethodPost, Pattern: "POST " + reap, Ability: AbilityRoot}
	r := httptest.NewRequest(http.MethodPost, reap, strings.NewReader(`{"dry_run":true}`))
	held, verdict, err := rt.agentDestructiveHold(context.Background(), rec, req, r)
	if err != nil || !held || verdict.Held == nil {
		t.Fatalf("held %v, verdict %+v, err %v", held, verdict, err)
	}
}

func TestAgentSelfUpgradeAttemptsNeedTheSameApproval(t *testing.T) {
	t.Parallel()
	for _, suffix := range []string{"", "/attempts/{id}/retry", "/attempts/{id}/fix"} {
		pattern := "POST /api/v1/updates/self-upgrade" + suffix
		if !isDestructiveAgentRequest(agentRequest{Method: http.MethodPost, Pattern: pattern, Ability: AbilityRoot}) {
			t.Errorf("%s runs for an agent without approval", pattern)
		}
	}
}
