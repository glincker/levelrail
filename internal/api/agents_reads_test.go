package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// agentReadKeywords marks plain read paths that may carry configuration, logs or data.
var agentReadKeywords = regexp.MustCompile(`log|export|env|config|audit|backup|secret|search|bundle|manifest|compose|diff|plan|iac|stack|project|variable|history|attention|activity|report|snapshot|download|output|runs|trace|metric|events|drift|k8s|kube|console|shell|/ai/|pipeline|deploy|job|task|stream|query|data|canvas|layout|group|topology|view|drain|restore|signing|retention|timeline|approval|preview|import|schedule|health|changes|alert|action|context`)

// agentOpenPublicReads are Public routes that gate on a Cloudflare access check inside the handler.
var agentOpenPublicReads = routeSet(
	"GET /api/v1/cloudflare/zones/{zone}/dns",
	"GET /api/v1/cloudflare/zones/{zone}/dns/export",
	"GET /api/v1/cloudflare/tunnels",
	"GET /api/v1/cloudflare/tunnels/{id}/status",
)

func TestAgentReadRoutesClassified(t *testing.T) {
	seen := map[string]bool{}
	abilityOf := map[string]string{}
	for _, route := range openAPIRoutes {
		if route.Method != http.MethodGet {
			continue
		}
		key := route.Method + " " + route.Path
		seen[key] = true
		abilityOf[key] = route.Ability
		if readTarget(key) != "" {
			continue
		}
		sensitive := route.Ability == "AbilityReadSensitive"
		if !sensitive && (route.Ability != "AbilityRead" || !agentReadKeywords.MatchString(route.Path)) {
			continue
		}
		if agentRefusedReads[key] == agentOpenReads[key] {
			t.Errorf("%s: list it in exactly one of agentRefusedReads or agentOpenReads (agents_reads.go)", key)
		}
	}
	for _, set := range []map[string]bool{agentRefusedReads, agentOpenReads} {
		for key := range set {
			if !seen[key] {
				t.Errorf("%s is not a registered read route, remove it", key)
			}
		}
	}
	for key := range agentOpenReads {
		if ab := abilityOf[key]; ab != "AbilityRead" && ab != "AbilityReadSensitive" && !agentOpenPublicReads[key] {
			t.Errorf("%s has ability %s, only read routes, or the listed Public routes with their own access check, may be open to agents", key, ab)
		}
	}
}

func TestAgentProductionReadsDenied(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	for name, env := range map[string]string{"devapp": "env_dev", "prodapp": "env_production"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 3000, Env: map[string]string{"MARK": "value-" + name}}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	token := createTestAgent(t, rt, loginTestSession(t, rt, db)).Token
	refused := func(target string) bool {
		got := gateDo(rt, "GET", target, token, "")
		return got.Code == http.StatusForbidden && strings.Contains(got.Body.String(), "production")
	}
	for _, target := range []string{
		"/api/v1/apps/prodapp", "/api/v2/apps/prodapp", "/api/v2/apps", "/api/v1/export", "/api/v1/search?q=value",
		"/api/v1/environments/env_production/env", "/api/v1/deployments",
	} {
		if !refused(target) {
			t.Errorf("GET %s was not refused", target)
		}
	}
	for _, target := range []string{"/api/v1/apps", "/api/v1/apps/devapp", "/api/v1/projects"} {
		if refused(target) {
			t.Errorf("GET %s was refused", target)
		}
	}
	list := gateDo(rt, "GET", "/api/v1/apps", token, "").Body.String()
	if strings.Contains(list, "value-prodapp") || !strings.Contains(list, "value-devapp") {
		t.Errorf("app listing did not filter only production configuration: %s", list)
	}
	// Some of these need abilities or features a test router lacks, so the gate is also checked directly.
	rec := &store.APIToken{AgentID: "agt_x"}
	for pattern, name := range map[string]string{
		"GET /api/v1/projects/{id}/export":             "",
		"GET /api/v1/incidents":                        "",
		"GET /api/v1/inventory/export":                 "",
		"GET /api/v1/domains/tls-report":               "",
		"GET /api/v1/storage/buckets/{id}/objects":     "",
		"GET /api/v1/static-sites/{name}/submissions":  "devapp",
		"GET /api/v1/apps/{name}/env/revisions":        "ghost",
		"GET /api/v1/databases/{name}/schema":          "ghost",
		"GET /api/v1/not-yet-classified/{id}/contents": "",
	} {
		req := agentRequest{Ability: AbilityReadSensitive, Method: "GET", Pattern: pattern, ResourceName: name}
		if reason, err := rt.agentProductionRefusal(ctx, rec, req); err != nil || reason == "" {
			t.Errorf("%q = %q, %v, want refusal", pattern, reason, err)
		}
	}
}

func TestAgentAlertHistoryHidesProduction(t *testing.T) {
	rt, db, adb, cookie := newNoiseRouter(t)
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
		if err := adb.RecordHistory(ctx, alerting.HistoryEntry{At: time.Now().Add(-time.Minute), RuleID: "r1", RuleName: "cpu", RuleKind: "threshold", App: name, Event: alerting.EventFired, Outcome: alerting.OutcomeSent}); err != nil {
			t.Fatal(err)
		}
	}
	for name, env := range map[string]string{"devdb": "env_dev", "proddb": "env_production"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetDatabaseEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
		if err := adb.RecordHistory(ctx, alerting.HistoryEntry{At: time.Now().Add(-time.Minute), RuleID: "branch", RuleName: "Database branch expiring", RuleKind: "branch", ResourceID: "database-branch:" + name + "@2030-01-01T00:00:00Z", Event: alerting.EventResolved, Outcome: alerting.OutcomeSent}); err != nil {
			t.Fatal(err)
		}
	}
	if err := adb.RecordHistory(ctx, alerting.HistoryEntry{At: time.Now().Add(-time.Minute), RuleID: "r1", RuleName: "cpu", RuleKind: "threshold", App: "ghostapp", Event: alerting.EventFired, Outcome: alerting.OutcomeSent}); err != nil {
		t.Fatal(err)
	}
	token := createTestAgent(t, rt, cookie).Token
	rec := gateDo(rt, "GET", "/api/v1/alert-history?include=changes", token, "")
	var got []alertHistoryResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	seen := map[string]bool{}
	for _, e := range got {
		seen[e.App+"|"+e.ResourceID] = true
		if e.Changes != nil || e.ChangesOmitted {
			t.Errorf("agent got changes for %+v", e)
		}
	}
	if len(got) != 2 || !seen["devapp|"] || !seen["|database-branch:devdb@2030-01-01T00:00:00Z"] {
		t.Errorf("agent history = %+v, want only devapp and the dev database branch", got)
	}
	if all := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/alert-history", ""); strings.Count(all.Body.String(), `"rule_id"`) != 5 {
		t.Errorf("user history lost entries: %s", all.Body.String())
	}
}

func TestAgentRefusedScopedPipelineReads(t *testing.T) {
	rt, _ := newTestRouter(t)
	rec := &store.APIToken{AgentID: "agt_x"}
	base := "GET /api/v1/projects/{id}/scoped-pipeline-runs/{rid}"
	for _, pattern := range []string{base + "/logs", base + "/logs/stream", base + "/artifacts", base + "/artifacts/{aid}/download"} {
		req := agentRequest{Ability: AbilityRead, Method: "GET", Pattern: pattern}
		if reason, err := rt.agentProductionRefusal(context.Background(), rec, req); err != nil || reason == "" {
			t.Errorf("%q = %q, %v, want refusal", pattern, reason, err)
		}
	}
}
