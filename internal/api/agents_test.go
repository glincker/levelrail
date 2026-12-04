package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAgentIdentityLifecycle(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	for name, env := range map[string]string{"devapp": "env_dev", "prodapp": "env_production"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	cookie := loginTestSession(t, rt, db)
	session := func(method, target, body string) *httptest.ResponseRecorder {
		return apiDo(t, rt, cookie, method, target, body)
	}

	for _, body := range []string{
		`{"name":"c","client_kind":"claude-code","abilities":["root"]}`,
		`{"name":"c","client_kind":"claude-code","abilities":["write:sensitive"]}`,
		`{"name":"c","client_kind":"claude-code","expires_in_days":91}`,
	} {
		if rec := session("POST", "/api/v1/agents", body); rec.Code != http.StatusBadRequest {
			t.Errorf("create %s = %d %s", body, rec.Code, rec.Body.String())
		}
	}
	rec := session("POST", "/api/v1/agents", `{"name":"coder","client_kind":"claude-code","abilities":["read","write"],"production":true}`)
	var created agentTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id, token := created.Agent.ID, created.Token
	if d := time.Until(created.Agent.ExpiresAt); d < 29*24*time.Hour || d > 30*24*time.Hour {
		t.Errorf("default lifetime = %s", d)
	}

	check := func(step, method, target string, want int) {
		t.Helper()
		if got := gateDo(rt, method, target, token, ""); got.Code != want {
			t.Errorf("%s: %s %s = %d %s, want %d", step, method, target, got.Code, got.Body.String(), want)
		}
	}
	check("own profile", "GET", "/api/v1/agents/me", 200)
	check("dev read", "GET", "/api/v1/apps/devapp", 200)
	check("no production", "GET", "/api/v1/apps/prodapp", 403)
	check("no agent admin", "GET", "/api/v1/agents", 403)
	check("cannot create agents", "POST", "/api/v1/agents", 401)
	check("cannot mint tokens", "POST", "/api/v1/auth/tokens", 401)
	if got := session("POST", "/api/v1/agents/"+id+"/production", `{"approved":true}`); got.Code != http.StatusForbidden {
		t.Errorf("owner production self approval = %d %s", got.Code, got.Body.String())
	}

	rows, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{AgentID: id})
	if err != nil || len(rows) == 0 || rows[0].AgentName != "coder" || rows[0].OnBehalfOf != "user:"+created.Agent.OwnerUserID {
		t.Errorf("agent audit rows = %+v, err %v", rows, err)
	}

	owner, err := db.GetUserByID(ctx, created.Agent.OwnerUserID)
	if err != nil {
		t.Fatal(err)
	}
	if got := capAgentAbilities([]string{AbilityRead, AbilityWrite}, []string{AbilityRead, AbilityWrite}, []string{AbilityRead}); len(got) != 1 {
		t.Errorf("owner cap = %v (owner %v)", got, owner.Abilities)
	}

	if got := session("POST", "/api/v1/agents/"+id+"/suspend", ""); got.Code != http.StatusOK {
		t.Fatalf("suspend = %d %s", got.Code, got.Body.String())
	}
	check("suspended", "GET", "/api/v1/apps/devapp", 401)
	if got := session("POST", "/api/v1/agents/"+id+"/resume", ""); got.Code != http.StatusOK {
		t.Fatalf("resume = %d %s", got.Code, got.Body.String())
	}
	check("resumed", "GET", "/api/v1/apps/devapp", 200)
	if got := session("POST", "/api/v1/agents/"+id+"/revoke", ""); got.Code != http.StatusOK {
		t.Fatalf("revoke = %d %s", got.Code, got.Body.String())
	}
	check("revoked", "GET", "/api/v1/apps/devapp", 401)
}
