package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentPassBodyTargets(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	bootstrapTestAdmin(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "passowner@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, u.ID)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "img:v1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAgentPassApps(ctx, "agt_pass", []string{"web"}); err != nil {
		t.Fatal(err)
	}
	agent := &store.APIToken{ID: "tok_1", AgentID: "agt_pass", AgentName: "bot", AgentProduction: true}
	request := func() *http.Request {
		r := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/deploy-spec", "")
		r.SetPathValue("name", "web")
		return r.WithContext(withAgentCall(r.Context(), agent))
	}
	for name, tc := range map[string]struct {
		target  string
		allowed bool
	}{
		"own new service":   {"web-worker", true},
		"unlisted existing": {"other", false},
		"new outside name":  {"stray", false},
	} {
		rec := httptest.NewRecorder()
		if got := rt.authorizeServiceNames(rec, request(), "web", []string{tc.target}); got != tc.allowed {
			t.Errorf("%s: allowed = %v (%d %s), want %v", name, got, rec.Code, rec.Body.String(), tc.allowed)
		}
	}

	rec := httptest.NewRecorder()
	if rt.refusePassDatabaseRefs(rec, request(), "web", []string{"maindb"}) || !strings.Contains(rec.Body.String(), agentReasonOutOfScope) {
		t.Fatalf("new database link = %d %s, want refused", rec.Code, rec.Body.String())
	}
}

func TestCreateAgentPassChecks(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	bootstrapTestAdmin(t, db)
	u := storeUserWithAbilitiesForTest(t, db, "creator@example.com", []string{AbilityRead, AbilityWrite, AbilityDeploy})
	cookie := sessionCookieForTest(t, rt, u.ID)
	for name, body := range map[string]string{
		"unknown app":   `{"name":"a","client_kind":"other","apps":["missing"]}`,
		"empty list":    `{"name":"a","client_kind":"other","apps":[]}`,
		"unknown field": `{"name":"a","client_kind":"other","app":["web"]}`,
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/agents", body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, rec.Code, rec.Body.String())
		}
	}
	agents, err := db.ListAgents(context.Background(), u.ID)
	if err != nil || len(agents) != 0 {
		t.Fatalf("agents = %v, %v, want none saved", agents, err)
	}
}
