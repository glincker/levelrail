package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/store"
)

// newServerContextAgent returns a router with a node and an open incident, and an operate mode agent.
func newServerContextAgent(t *testing.T, production bool, abilities string) (*Router, *store.DB, string) {
	t.Helper()
	rt, db := newTestRouter(t)
	rt.SetIncidents(db, 64)
	ctx := context.Background()
	seedServerContext(t, db)
	seedInternalIncident(t, db, "intid1")
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, rt, loginTestSession(t, rt, db), http.MethodPost, "/api/v1/agents",
		`{"name":"coder","client_kind":"claude-code","abilities":`+abilities+`}`)
	var created agentTokenResponse
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &created) != nil {
		t.Fatalf("create agent = %d %s", rec.Code, rec.Body.String())
	}
	if production {
		if err := db.SetAgentProductionApproval(ctx, created.Agent.ID, "approver"); err != nil {
			t.Fatal(err)
		}
	}
	return rt, db, created.Token
}

func serverContextAudits(t *testing.T, db *store.DB) []store.AuditEntry {
	t.Helper()
	all, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(e store.AuditEntry) bool { return e.Path != "/api/v1/server-context" })
}

func wantUnavailable(t *testing.T, out apiclient.ServerContext, body string, sections ...string) {
	t.Helper()
	for _, s := range sections {
		if !slices.Contains(out.Unavailable, s) {
			t.Errorf("%s not marked unavailable: %s", s, body)
		}
	}
}

func TestServerContextRestrictedAgent(t *testing.T) {
	rt, db, token := newServerContextAgent(t, false, `["read","read:sensitive"]`)
	out, body := getServerContext(t, rt, token)
	wantUnavailable(t, out, body, "problems", "incidents", "servers")
	if len(out.Problems)+len(out.Incident)+len(out.Servers) != 0 || strings.Contains(body, "INTTITLE") || strings.Contains(body, "worker-one") {
		t.Errorf("restricted agent context = %s", body)
	}
	if got := serverContextAudits(t, db); len(got) != 0 {
		t.Errorf("audited a read with neither section: %+v", got)
	}
}

func TestServerContextAllowPolicyDoesNotLiftAgent(t *testing.T) {
	rt, db, token := newServerContextAgent(t, true, `["read"]`)
	rec, err := db.GetAPITokenByHash(context.Background(), hashToken(token))
	if err != nil {
		t.Fatal(err)
	}
	attachTestPolicy(t, db, "lift", "Allow", "*", "status-page", store.PrincipalTypeToken, rec.ID)
	out, body := getServerContext(t, rt, token)
	wantUnavailable(t, out, body, "incidents", "servers")
	if len(out.Incident) != 0 || strings.Contains(body, "INTTITLE") {
		t.Errorf("an Allow policy lifted a read only agent: %s", body)
	}
}

func TestServerContextAgentReadOfIncidentsIsAudited(t *testing.T) {
	rt, db, token := newServerContextAgent(t, true, `["read","read:sensitive"]`)
	out, body := getServerContext(t, rt, token)
	if len(out.Incident) != 1 || len(out.Servers) != 0 {
		t.Fatalf("context = %s", body)
	}
	got := serverContextAudits(t, db)
	if len(got) != 1 || got[0].Ability != AbilityReadSensitive || got[0].ActorType != "token" || got[0].AgentName != "coder" {
		t.Errorf("audit rows = %+v", got)
	}
}

func TestServerContextRootAgentInOperateModeGetsNoServers(t *testing.T) {
	rt, db, _ := newServerContextAgent(t, false, `["read"]`)
	const plain = "named-agent-root"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: "tok_agent_root", Name: "bot", AgentName: "bot", TokenHash: hashToken(plain), Abilities: []string{AbilityRoot},
	}); err != nil {
		t.Fatal(err)
	}
	out, body := getServerContext(t, rt, plain)
	wantUnavailable(t, out, body, "servers")
	if len(out.Servers) != 0 || strings.Contains(body, "worker-one") {
		t.Errorf("operate mode agent listed servers: %s", body)
	}

	person := seedMatrixToken(t, db, "person-root", []string{AbilityRoot})
	if all, body := getServerContext(t, rt, person); len(all.Servers) != 1 {
		t.Fatalf("root context = %s", body)
	}
	if !slices.ContainsFunc(serverContextAudits(t, db), func(e store.AuditEntry) bool {
		return e.ActorID == "person-root" && e.Ability == AbilityRoot
	}) {
		t.Error("reading servers was not audited")
	}
}
