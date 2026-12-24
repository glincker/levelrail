package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/ingresstrust"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestFirewallEdge_DashboardLockoutCannotBeForced(t *testing.T) {
	rt, c := fwRouter(t)
	settings, err := rt.ingressSettings.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings.PrimaryDomain = "panel.example.com"
	if err := rt.ingressSettings.UpdateIngressSettings(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	if err := rt.LoadEdgeFirewall(t.Context()); err != nil {
		t.Fatal(err)
	}
	all := `{"name":"All","enabled":true,"action":"deny","conditions":[{"field":"path","op":"starts_with","value":"/"}]}`
	refused := func(method, path, body string) {
		t.Helper()
		rec := fwCall(t, rt, c, method, path, body)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dashboard_lockout") {
			t.Fatalf("%s %s = %d %s", method, path, rec.Code, rec.Body.String())
		}
	}
	refused(http.MethodPost, "/rules?force=true", all)
	refused(http.MethodPost, "/block?force=true", `{"ip":"0.0.0.0/0"}`)

	tried := strings.Replace(all, `"action"`, `"dry_run":true,"action"`, 1)
	rec := fwCall(t, rt, c, http.MethodPost, "/rules", tried)
	var rule edgeFirewallRuleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &rule); err != nil || rec.Code != http.StatusCreated || !rule.DryRun {
		t.Fatalf("a tried rule stops nothing and must save: %d %s", rec.Code, rec.Body.String())
	}
	refused(http.MethodPut, "/rules/"+rule.ID+"?force=true", all)

	rec = fwCall(t, rt, c, http.MethodPost, "/rules", strings.Replace(all, `"action"`, `"scope":"a.example.com","action"`, 1))
	if rec.Code != http.StatusCreated {
		t.Fatalf("a rule on another host = %d %s", rec.Code, rec.Body.String())
	}

	// An allow entry makes the promotion safe, and then cannot be removed.
	rec = fwCall(t, rt, c, http.MethodPost, "/allow", `{"ip":"192.0.2.0/24"}`)
	var allow edgeFirewallRuleResource
	if err := json.Unmarshal(rec.Body.Bytes(), &allow); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("allow = %d %s", rec.Code, rec.Body.String())
	}
	if rec := fwCall(t, rt, c, http.MethodPut, "/rules/"+rule.ID, all); rec.Code != http.StatusOK {
		t.Fatalf("promote behind an allow = %d %s", rec.Code, rec.Body.String())
	}
	refused(http.MethodDelete, "/rules/"+allow.ID, "")
}

func TestFirewallEdge_PreviewAndAppScope(t *testing.T) {
	rt, c := fwRouter(t)
	rt.edgeFW.engine.Finished(&edgefw.Request{Method: "GET", Host: "a.example.com", Path: "/admin/x", IP: mustAddr("198.51.100.4")}, edgefw.Verdict{}, 200, time.Now())
	rec := fwCall(t, rt, c, http.MethodPost, "/rules/preview", denyAdmin)
	var p edgefw.Preview
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != 200 || p.Matched != 1 || p.Samples[0].Path != "/admin/x" {
		t.Fatalf("preview = %d %s", rec.Code, rec.Body.String())
	}
	rec = fwCall(t, rt, c, http.MethodPost, "/rules", strings.Replace(denyAdmin, `"action"`, `"scope":"app:nope","action"`, 1))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"scope"`) {
		t.Fatalf("unknown app scope = %d %s", rec.Code, rec.Body.String())
	}
}

func TestFirewallEdge_VerifiedClientsSurviveOlderClients(t *testing.T) {
	rt, c := fwRouter(t)
	base := `{"bot_mode":"off","ai_bot_mode":"off","bans_enabled":true`
	if rec := fwCall(t, rt, c, http.MethodPut, "/settings", base+`,"verified_bots":true,"verified_clients":[{"name":"Mon","user_agent":"moncheck","ranges":["198.51.100.0/24"]}]}`); rec.Code != 200 {
		t.Fatalf("save = %d %s", rec.Code, rec.Body.String())
	}
	if rec := fwCall(t, rt, c, http.MethodPut, "/settings", base+`}`); rec.Code != 200 {
		t.Fatalf("older client = %d", rec.Code)
	}
	if s := rt.edgeFW.engine.CurrentSettings(); !s.VerifiedBots || len(s.VerifiedClients) != 1 {
		t.Fatalf("settings lost: %+v", s)
	}
}

func TestFirewallEdge_OnlyBrowserSessionsKeepTheDashboard(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.edgeFW.engine = edgefw.New(edgefw.DefaultLimits(), trafficpolicy.DefaultLimits())
	eng := rt.edgeFW.engine
	eng.SetDashboardHosts([]string{"panel.example.com"})
	eng.SetRules([]edgefw.Rule{{ID: "all", Name: "all", Enabled: true, Action: edgefw.ActionDeny,
		Conditions: []edgefw.Condition{{Field: edgefw.FieldPath, Op: edgefw.OpStartsWith, Value: "/"}}}})
	cookie := loginTestSession(t, rt, db)
	token := seedMatrixToken(t, db, "ci", []string{AbilityRead, AbilityDeploy})
	kept := func(r *http.Request, ip string) bool {
		r.RemoteAddr = "172.17.0.1:4000"
		r.Header.Set("X-Forwarded-For", ip)
		r.Header.Set(ingresstrust.HeaderName, ingresstrust.Secret())
		IngressHopMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { rt.keepDashboardOpen(r) })).ServeHTTP(httptest.NewRecorder(), r)
		v := eng.Evaluate(&edgefw.Request{Method: "GET", Host: "panel.example.com", Path: "/", IP: mustAddr(ip)}, time.Now())
		return v.Action != edgefw.ActionDeny
	}
	if kept(bearerRequest(http.MethodPost, fwBase+"/rules", "", token), "198.51.100.20") {
		t.Error("a token kept the dashboard open for its address")
	}
	if !kept(authedRequest(t, cookie, http.MethodPost, fwBase+"/rules", ""), "198.51.100.21") {
		t.Error("a browser session lost the dashboard")
	}
}

func TestFirewallEdge_LimitedCallersCannotSeeAllVisitors(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.edgeFW.engine = edgefw.New(edgefw.DefaultLimits(), trafficpolicy.DefaultLimits())
	abilities := []string{AbilityRead, AbilityReadSensitive, AbilityDeploy}
	free, limited := seedMatrixToken(t, db, "free", abilities), seedMatrixToken(t, db, "limited", abilities)
	if err := db.SavePolicy(t.Context(), store.Policy{ID: "pol_fw", Name: "fw", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["app:secret"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(t.Context(), "att_fw", "pol_fw", store.PrincipalTypeToken, "limited"); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		method, path, body string
		free               int
	}{
		{http.MethodPost, "/rules/preview", denyAdmin, http.StatusOK},
		{http.MethodGet, "/scanners", "", http.StatusOK},
		{http.MethodDelete, "/scanners/198.51.100.4", "", http.StatusNotFound},
		{http.MethodGet, "/traffic", "", http.StatusOK},
		{http.MethodGet, "/bans", "", http.StatusOK},
	} {
		if got := servePolicy(rt, bearerRequest(tt.method, fwBase+tt.path, tt.body, limited)).Code; got != http.StatusForbidden {
			t.Errorf("%s %s limited = %d, want 403", tt.method, tt.path, got)
		}
		if got := servePolicy(rt, bearerRequest(tt.method, fwBase+tt.path, tt.body, free)).Code; got != tt.free {
			t.Errorf("%s %s = %d, want %d", tt.method, tt.path, got, tt.free)
		}
	}
}
