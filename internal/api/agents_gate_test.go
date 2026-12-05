package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func createTestAgent(t *testing.T, rt *Router, cookie *http.Cookie) agentTokenResponse {
	t.Helper()
	rec := apiDo(t, rt, cookie, "POST", "/api/v1/agents", `{"name":"coder","client_kind":"claude-code","abilities":["read","write","deploy"]}`)
	var created agentTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	return created
}

func TestAgentProductionGateUnplacedTargets(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	// An app literally named "bulk" must not lend its environment to the bulk route.
	for _, name := range []string{"devapp", "bulk", "import-bundle"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, name, "env_dev"); err != nil {
			t.Fatal(err)
		}
	}
	token := createTestAgent(t, rt, loginTestSession(t, rt, db)).Token
	for _, tc := range []struct {
		method, target string
		refused        bool
	}{
		{"POST", "/api/v1/apps/bulk", true},
		{"POST", "/api/v1/apps/import-bundle", true},
		{"POST", "/api/v1/apps/repo-plan", true},
		{"POST", "/api/v1/apps/ghost/restart", true},
		{"POST", "/api/v1/apply", true},
		{"POST", "/api/v1/stacks/s1/apply", true},
		{"POST", "/api/v1/projects/p1/restart", true},
		{"POST", "/api/v1/resources/tags/bulk", true},
		{"POST", "/api/v1/apps/devapp/promote", true},
		{"POST", "/api/v1/apps/devapp/clone", true},
		{"PUT", "/api/v1/apps/devapp/environment", true},
		{"POST", "/api/v1/apps/devapp/restart", false},
		{"GET", "/api/v1/apps/devapp", false},
		{"GET", "/api/v1/apps", false},
	} {
		got := gateDo(rt, tc.method, tc.target, token, `{}`)
		refused := got.Code == http.StatusForbidden && strings.Contains(got.Body.String(), "production")
		if refused != tc.refused {
			t.Errorf("%s %s = %d %s, want refused %v", tc.method, tc.target, got.Code, got.Body.String(), tc.refused)
		}
	}
	// The handlers need abilities agents may not hold, so the gate is also checked directly.
	rec := &store.APIToken{AgentID: "agt_x"}
	for _, pattern := range []string{"POST /api/v1/databases/bulk", "POST /api/v1/databases/{name}/restart", ""} {
		req := agentRequest{Method: "POST", Pattern: pattern, ResourceKind: "database", ResourceName: "bulk"}
		if reason, err := rt.agentProductionRefusal(ctx, rec, req); err != nil || reason == "" {
			t.Errorf("%q = %q, %v, want refusal", pattern, reason, err)
		}
	}
}

func TestAgentAdminSuspensionNeedsAdmin(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	owner := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy}).ID)
	id := createTestAgent(t, rt, owner).Agent.ID
	step := func(who *http.Cookie, action string, want int) {
		t.Helper()
		if got := apiDo(t, rt, who, "POST", "/api/v1/agents/"+id+"/"+action, ""); got.Code != want {
			t.Errorf("%s = %d %s, want %d", action, got.Code, got.Body.String(), want)
		}
	}
	step(owner, "suspend", http.StatusOK)
	step(admin, "resume", http.StatusForbidden)
	step(owner, "resume", http.StatusOK)
	step(admin, "suspend", http.StatusOK)
	step(owner, "resume", http.StatusForbidden)
	step(owner, "suspend", http.StatusOK)
	step(owner, "resume", http.StatusForbidden)
	step(admin, "resume", http.StatusOK)
	step(owner, "suspend", http.StatusOK)
	step(admin, "suspend", http.StatusOK)
	step(owner, "resume", http.StatusForbidden)
}
