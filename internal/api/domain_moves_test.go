package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/domainmove"
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func moveTestRouter(t *testing.T, apps ...store.DesiredService) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.secrets = secrets.NewManager(db, mk)
	rt.edgeFW.engine = edgefw.New(edgefw.DefaultLimits(), trafficpolicy.DefaultLimits())
	rt.runtimeSettings = runtimesettings.New(nil, func(name string) (string, bool) {
		v, ok := map[string]string{"APP_DOMAIN_MOVES_SERVE_TIMEOUT": "1s", "APP_DOMAIN_MOVES_POLL_INTERVAL": "10ms"}[name]
		return v, ok
	})
	rt.detectPublicIPs = func(context.Context) []string { return []string{"203.0.113.7"} }
	rt.lookupHost = func(context.Context, string) ([]string, error) { return []string{"203.0.113.7"}, nil }
	hosts := map[string][]string{}
	for _, svc := range apps {
		if err := db.SaveDesiredService(context.Background(), svc); err != nil {
			t.Fatal(err)
		}
		for _, d := range svc.Domains {
			next, _ := domainmove.MapHost(d, "old.com", "new.io")
			hosts[d], hosts[next] = []string{"203.0.113.7"}, []string{"203.0.113.7"}
		}
	}
	rt.domainAuto.verify = verifySeams{prober: &verifyFakeProber{}, resolver: verifyFakeResolver{hosts: hosts}}
	return rt, db, loginTestSession(t, rt, db)
}

func planMove(t *testing.T, rt *Router, cookie *http.Cookie) domainmove.Plan {
	t.Helper()
	rec := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/plan", `{"from":"old.com","to":"new.io"}`)
	var plan domainmove.Plan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	return plan
}

func waitMove(t *testing.T, rt *Router, cookie *http.Cookie, id string) domainmove.Move {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		rec := sdReq(t, rt, cookie, http.MethodGet, "/api/v1/domains/moves/"+id+"/progress", "")
		var m domainmove.Move
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
		}
		if _, running := domainMoveRunning.Load(rt); !running {
			return m
		}
		if time.Now().After(deadline) {
			t.Fatalf("move did not finish: %s", rec.Body.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestPlanDomainMoveFindsBlockersAndCountsHiddenApps(t *testing.T) {
	rt, db, cookie := moveTestRouter(t,
		store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com", "app.notold.com"}},
		store.DesiredService{Name: "protected", Image: "img:v1", Port: 80, Domains: []string{"vault.old.com"}},
		store.DesiredService{Name: "secret", Image: "img:v1", Port: 80, Domains: []string{"secret.old.com"}},
		store.DesiredService{Name: "worker", Image: "img:v1", Env: map[string]string{"API": "https://app.old.com", "OTHER": "https://app.old.com.au"}},
	)
	ctx := context.Background()
	// No secrets manager, so the password cannot be copied.
	if err := db.SetDomainBasicAuth(ctx, "vault.old.com", "ops"); err != nil {
		t.Fatal(err)
	}
	user, err := db.GetUserByEmail(ctx, testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	policy := denyPolicy("hide-secret", AbilityRead, "app:secret")
	policy.ID = "pol_hide"
	if err := db.SavePolicy(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_hide", policy.ID, store.PrincipalTypeUser, user.ID); err != nil {
		t.Fatal(err)
	}

	plan := planMove(t, rt, cookie)
	if plan.Hidden != 1 || len(plan.Hosts) != 2 {
		t.Fatalf("plan = %+v, want 2 hosts and 1 hidden app", plan)
	}
	blockers := map[string][]string{}
	for _, h := range plan.Hosts {
		blockers[h.Old] = h.Blockers
	}
	if len(blockers["app.old.com"]) != 0 || !slices.Contains(blockers["vault.old.com"], domainmove.ReasonSecretCopy) {
		t.Errorf("blockers = %v", blockers)
	}
	i := slices.IndexFunc(plan.Apps, func(a domainmove.AppPlan) bool { return a.App == "worker" })
	if i < 0 || !slices.Equal(plan.Apps[i].Variables, []string{"API"}) || !slices.Contains(plan.Apps[i].Blockers, domainmove.ReasonNoReleaseInfo) {
		t.Errorf("apps = %+v", plan.Apps)
	}
}

func TestDomainMoveCopiesProtectionRedirectsAndUndoes(t *testing.T) {
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
	ctx := context.Background()
	if err := db.SetDomainWAF(ctx, "app.old.com", true, store.DomainWAFModeBlock, 5, 5); err != nil {
		t.Fatal(err)
	}
	plan := planMove(t, rt, cookie)

	rec := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves", `{"from":"old.com","to":"new.io","plan_hash":"stale"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale plan = %d %s", rec.Code, rec.Body.String())
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); len(svc.Domains) != 1 {
		t.Fatalf("a refused start changed the app: %v", svc.Domains)
	}

	rec = sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves", `{"from":"old.com","to":"new.io","plan_hash":"`+plan.Hash+`"}`)
	var started domainmove.Move
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	m := waitMove(t, rt, cookie, started.ID)
	if m.Status != domainmove.StatusDone {
		t.Fatalf("move = %+v", m)
	}
	waf, found, err := db.GetDomainWAF(ctx, "app.new.io")
	if err != nil || !found || !waf.WAFEnabled || waf.WAFMode != store.DomainWAFModeBlock {
		t.Errorf("new host firewall = %+v %v %v", waf, found, err)
	}
	redirect, found, err := db.GetDomainRedirect(ctx, "app.old.com")
	if err != nil || !found || redirect.TargetURL != "https://app.new.io" {
		t.Errorf("redirect = %+v %v %v", redirect, found, err)
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); !slices.Equal(svc.Domains, []string{"app.old.com", "app.new.io"}) {
		t.Errorf("domains = %v", svc.Domains)
	}
	for _, action := range []string{auditMoveHostAdded, auditMoveRedirect} {
		rows := moveAudit(t, db, action)
		if len(rows) != 1 || !strings.HasPrefix(rows[0].Path, "/api/v1/apps/web/domains") || rows[0].StatusCode != http.StatusOK {
			t.Errorf("audit %s = %+v", action, rows)
		}
	}

	rec = sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/"+m.ID+"/undo", `{"as_of":"2000-01-01T00:00:00Z"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale undo = %d %s", rec.Code, rec.Body.String())
	}
	asOf, _ := m.UpdatedAt.MarshalText()
	rec = sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/"+m.ID+"/undo", `{"as_of":"`+string(asOf)+`"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("undo = %d %s", rec.Code, rec.Body.String())
	}
	if m = waitMove(t, rt, cookie, m.ID); m.Status != domainmove.StatusUndone {
		t.Fatalf("undone = %+v", m)
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); !slices.Equal(svc.Domains, []string{"app.old.com"}) {
		t.Errorf("domains after undo = %v", svc.Domains)
	}
	if _, found, _ := db.GetDomainRedirect(ctx, "app.old.com"); found {
		t.Error("redirect left after undo")
	}
}

func TestDomainMoveResumesAfterARestart(t *testing.T) {
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
	ctx := context.Background()
	plan := planMove(t, rt, cookie)
	rec := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves", `{"from":"old.com","to":"new.io","plan_hash":"`+plan.Hash+`"}`)
	var started domainmove.Move
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	waitMove(t, rt, cookie, started.ID)

	// A process that died mid run leaves the stored status at running.
	stored, err := db.GetDomainMove(ctx, started.ID)
	if err != nil {
		t.Fatal(err)
	}
	var record domainmove.Record
	if err := json.Unmarshal(stored.Record, &record); err != nil {
		t.Fatal(err)
	}
	record.Move.Status = domainmove.StatusRunning
	stored.Status = domainmove.StatusRunning
	if stored.Record, err = json.Marshal(record); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDomainMove(ctx, stored); err != nil {
		t.Fatal(err)
	}
	if m := waitMove(t, rt, cookie, started.ID); m.Status != domainmove.StatusInterrupted {
		t.Fatalf("status = %s, want interrupted", m.Status)
	}

	rec = sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/"+started.ID+"/resume", `{}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("resume = %d %s", rec.Code, rec.Body.String())
	}
	if m := waitMove(t, rt, cookie, started.ID); m.Status != domainmove.StatusDone {
		t.Fatalf("resumed = %+v", m)
	}
	if svc, _ := db.GetDesiredService(ctx, "web"); !slices.Equal(svc.Domains, []string{"app.old.com", "app.new.io"}) {
		t.Errorf("domains after resume = %v", svc.Domains)
	}
}

func moveAudit(t *testing.T, db *store.DB, action string) []store.AuditEntry {
	t.Helper()
	rows, err := db.ListAuditEntries(context.Background(), 20, nil, store.AuditEntryFilter{Action: action})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// moveJob plans old.com to new.io and returns the job a start would run, signed in with cookie.
func moveJob(t *testing.T, rt *Router, db *store.DB, r *http.Request) *moveRun {
	t.Helper()
	r = r.WithContext(authMemoBypass(r.Context()))
	plan, err := rt.planDomainMove(r, db, domainmove.PlanRequest{From: "old.com", To: "new.io"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rec := &domainmove.Record{Wrote: map[string]bool{}, Move: domainmove.Move{ID: "mv1", From: "old.com", To: "new.io", Status: domainmove.StatusRunning, CreatedAt: now, UpdatedAt: now}}
	for _, h := range plan.Hosts {
		rec.Move.Hosts = append(rec.Move.Hosts, domainmove.HostState{HostPlan: h, State: domainmove.StatePending})
	}
	for _, a := range plan.Apps {
		rec.Move.Apps = append(rec.Move.Apps, domainmove.AppState{AppPlan: a, State: domainmove.StatePending})
	}
	return rt.newMoveRun(r, db, rec)
}

func protectWeb(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	at := time.Now().UTC().Format(time.RFC3339)
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env-prod"); err != nil {
		t.Fatal(err)
	}
}

func webDomains(t *testing.T, db *store.DB) []string {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return svc.Domains
}

func TestPlanDomainMoveBlocksOnRulesThatNameTheOldHost(t *testing.T) {
	cases := []struct {
		name string
		rule store.EdgeFirewallRule
		want string
	}{
		{"scope", store.EdgeFirewallRule{Scope: "app.old.com", Enabled: true, Conditions: `[{"field":"path","op":"glob","value":"*"}]`}, domainmove.ReasonFirewallRule},
		{"host condition", store.EdgeFirewallRule{Enabled: true, Conditions: `[{"field":"host","op":"glob","value":"*.old.com"},{"field":"method","op":"equals","value":"POST"}]`}, domainmove.ReasonFirewallRule},
		{"unreadable", store.EdgeFirewallRule{Enabled: true, Conditions: `broken`}, domainmove.ReasonFirewallState},
		{"disabled", store.EdgeFirewallRule{Scope: "app.old.com", Conditions: `[{"field":"path","op":"glob","value":"*"}]`}, ""},
		{"other host", store.EdgeFirewallRule{Scope: "app.other.com", Enabled: true, Conditions: `[{"field":"path","op":"glob","value":"*"}]`}, ""},
		{"app scope", store.EdgeFirewallRule{Scope: "app:web", Enabled: true, Conditions: `[{"field":"path","op":"glob","value":"*"}]`}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
			before := planMove(t, rt, cookie)
			tc.rule.ID, tc.rule.Name, tc.rule.Action = "fwr_1", "r", "deny"
			if _, err := db.CreateEdgeFirewallRule(context.Background(), tc.rule); err != nil {
				t.Fatal(err)
			}
			after := planMove(t, rt, cookie)
			if tc.want == "" {
				if len(after.Hosts[0].Blockers) != 0 || after.Hash != before.Hash {
					t.Fatalf("blockers = %v", after.Hosts[0].Blockers)
				}
				return
			}
			if !slices.Contains(after.Hosts[0].Blockers, tc.want) || after.Hash == before.Hash {
				t.Fatalf("blockers = %v, hash changed = %v", after.Hosts[0].Blockers, after.Hash != before.Hash)
			}
		})
	}
}

func TestPlanDomainMoveProtectedEnvironmentAndAttachedHost(t *testing.T) {
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com", "app.new.io"}})
	if plan := planMove(t, rt, cookie); len(plan.Hosts) != 1 || len(plan.Hosts[0].Blockers) != 0 {
		t.Fatalf("a new name the app already serves is not taken: %+v", plan.Hosts)
	}
	protectWeb(t, db)
	if plan := planMove(t, rt, cookie); !slices.Contains(plan.Hosts[0].Blockers, domainmove.ReasonProtectedEnv) {
		t.Fatalf("blockers = %v", plan.Hosts[0].Blockers)
	}
}

func TestDomainMoveStepsRecheckTheCaller(t *testing.T) {
	rt, db, _ := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
	ctx := context.Background()
	const plaintext = "lr_move_token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_move", Name: "mover", TokenHash: hashToken(plaintext), Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/domains/moves", nil)
	r.Header.Set("Authorization", "Bearer "+plaintext)
	j := moveJob(t, rt, db, r)
	if why := j.refused("web"); why != "" {
		t.Fatalf("refused = %q", why)
	}
	if err := db.SetAppProtection(ctx, "web", "hands off", "alice"); err != nil {
		t.Fatal(err)
	}
	if why := j.refused("web"); why != domainmove.ReasonLocked {
		t.Fatalf("locked app: refused = %q", why)
	}
	if err := db.RevokeAPIToken(ctx, "tok_move"); err != nil {
		t.Fatal(err)
	}
	h := &j.rec.Move.Hosts[0]
	if j.addHost(h) || h.Reason != domainmove.ReasonSignIn || len(webDomains(t, db)) != 1 {
		t.Fatalf("revoked token: host = %+v, domains = %v", h, webDomains(t, db))
	}
	rows := moveAudit(t, db, auditMoveHostAdded)
	if len(rows) != 1 || rows[0].StatusCode != http.StatusForbidden || rows[0].ActorID != "tok_move" || !strings.Contains(rows[0].Detail, domainmove.ReasonSignIn) {
		t.Errorf("audit = %+v", rows)
	}
}

func TestDomainMoveRefusesAgentTokens(t *testing.T) {
	rt, db, cookie := moveTestRouter(t)
	created := createTestAgent(t, rt, cookie)
	rec, err := rt.lookupBearerToken(t.Context(), created.Token)
	if err != nil {
		t.Fatal(err)
	}
	token := httptest.NewRequest(http.MethodPost, "/api/v1/domains/moves", nil)
	token = token.WithContext(withTokenIdentity(withAgentName(token.Context(), rec.AgentName), rec))
	pinned, err := rt.sessions.createPinned(rec.ID, rec.Abilities, rec.Name)
	if err != nil {
		t.Fatal(err)
	}
	link := authedRequest(t, &http.Cookie{Name: sessionCookieName, Value: pinned, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}, http.MethodPost, "/api/v1/domains/moves", "")
	for name, r := range map[string]*http.Request{"token": token, "session link": link} {
		for step, h := range map[string]http.HandlerFunc{"start": rt.handleStartDomainMove, "resume": rt.handleResumeDomainMove, "undo": rt.handleUndoDomainMove} {
			w := httptest.NewRecorder()
			h(w, r)
			if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "agent tokens") {
				t.Errorf("%s with %s = %d %s", step, name, w.Code, w.Body.String())
			}
		}
	}
	if list, err := db.ListDomainMoves(t.Context(), 5); err != nil || len(list) != 0 {
		t.Errorf("moves = %v %v", list, err)
	}
	if rt.refuseAgentMove(httptest.NewRecorder(), authedRequest(t, cookie, http.MethodPost, "/", "")) {
		t.Error("a person was refused")
	}
}

func TestDomainMoveStopsAHostWhoseProtectionDrifted(t *testing.T) {
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
	ctx := context.Background()
	j := moveJob(t, rt, db, authedRequest(t, cookie, http.MethodPost, "/api/v1/domains/moves", ""))
	h := &j.rec.Move.Hosts[0]
	if !j.addHost(h) || !h.Added {
		t.Fatalf("host = %+v", h)
	}
	if err := db.SetDomainWAF(ctx, "app.old.com", true, store.DomainWAFModeBlock, 5, 5); err != nil {
		t.Fatal(err)
	}
	for i := range j.rec.Move.Apps {
		j.rec.Move.Apps[i].State = domainmove.StateDone
	}
	h.State = domainmove.StateServed
	j.redirectHosts()
	if _, found, _ := db.GetDomainRedirect(ctx, "app.old.com"); found || h.State != domainmove.StateKept || h.Reason != domainmove.ReasonNewDiffers {
		t.Fatalf("redirected = %v, host = %+v", found, h)
	}
	// Checked again as an unfinished host, the move takes its own name off.
	h.State = domainmove.StateWaiting
	if j.addHost(h) || h.Added || !slices.Equal(webDomains(t, db), []string{"app.old.com"}) {
		t.Fatalf("host = %+v, domains = %v", h, webDomains(t, db))
	}
}

func TestDomainMoveUndoKeepsTheNewHostWhenTheOldIsGone(t *testing.T) {
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
	j := moveJob(t, rt, db, authedRequest(t, cookie, http.MethodPost, "/api/v1/domains/moves", ""))
	h := &j.rec.Move.Hosts[0]
	if !j.addHost(h) {
		t.Fatalf("host = %+v", h)
	}
	if _, _, err := db.EditServiceDomains(context.Background(), "web", func([]string) ([]string, error) { return []string{"app.new.io"}, nil }); err != nil {
		t.Fatal(err)
	}
	rt.undoDomainMove(j.r, db, j.rec)
	if !slices.Equal(webDomains(t, db), []string{"app.new.io"}) || h.Reason != domainmove.ReasonOldGone || j.rec.Move.Status != domainmove.StatusAttention {
		t.Fatalf("domains = %v, host = %+v", webDomains(t, db), h)
	}
}

func TestDomainMoveHoldsTheRedirectForAHiddenApp(t *testing.T) {
	rt, db, cookie := moveTestRouter(t,
		store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}},
		store.DesiredService{Name: "secret", Image: "img:v1", Env: map[string]string{"API": "https://app.old.com"}},
	)
	ctx := context.Background()
	user, err := db.GetUserByEmail(ctx, testAdminUsername)
	if err != nil {
		t.Fatal(err)
	}
	attachTestPolicy(t, db, "hide-secret", "Deny", AbilityRead, "app:secret", store.PrincipalTypeUser, user.ID)
	plan := planMove(t, rt, cookie)
	rec := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves", `{"from":"old.com","to":"new.io","plan_hash":"`+plan.Hash+`"}`)
	var started domainmove.Move
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("start = %d %s", rec.Code, rec.Body.String())
	}
	m := waitMove(t, rt, cookie, started.ID)
	if _, found, _ := db.GetDomainRedirect(ctx, "app.old.com"); found || m.Hosts[0].Reason != domainmove.ReasonHeld {
		t.Fatalf("redirected = %v, move = %+v", found, m)
	}
	if raw, _ := json.Marshal(m); strings.Contains(string(raw), "secret\"") {
		t.Errorf("the hidden app is named: %s", raw)
	}
}

func TestDomainMoveVariablesAreSealedAndPutBack(t *testing.T) {
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"},
		Env: map[string]string{"URL": "https://user:hunter2@app.old.com"}}) //nolint:gosec // G101: made-up credentials the redaction is tested with
	ctx := context.Background()
	snapshotFor(t, db, nil)
	raw := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/plan", `{"from":"old.com","to":"new.io"}`).Body.String()
	if strings.Contains(raw, "values_hash") || strings.Contains(raw, "settings_fingerprint") {
		t.Errorf("the plan shows a hash of values: %s", raw)
	}
	j := moveJob(t, rt, db, authedRequest(t, cookie, http.MethodPost, "/api/v1/domains/moves", ""))
	j.rec.Move.Hosts[0].State = domainmove.StateServed
	a := &j.rec.Move.Apps[0]
	env := func() string {
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return svc.Env["URL"]
	}
	const old, next = "https://user:hunter2@app.old.com", "https://user:hunter2@app.new.io" //nolint:gosec // G101: made-up credentials the redaction is tested with

	// Nothing releases the restart here: the old value goes back, and stays kept until a release has it.
	if reason, detail := j.moveApp(a); reason != domainmove.ReasonUnhealthy || env() != old || !j.rec.Wrote["web"] {
		t.Fatalf("reason = %q %q, wrote = %v", reason, detail, j.rec.Wrote)
	}
	rows := moveAudit(t, db, auditMoveVariables)
	if len(rows) != 1 || !strings.Contains(rows[0].Detail, "URL") || strings.Contains(rows[0].Detail, "hunter2") {
		t.Errorf("audit = %+v", rows)
	}

	// The app runs with the new value; then its environment starts to need approval.
	if err := j.keepWrite("web", domainmove.Write{Before: map[string]string{"URL": old}, After: map[string]string{"URL": next}}); err != nil {
		t.Fatal(err)
	}
	before, after, found, err := db.GetDomainMoveValues(ctx, "mv1", "web")
	stored, gerr := db.GetDomainMove(ctx, "mv1")
	if err != nil || gerr != nil || !found || strings.Contains(string(before)+string(after)+string(stored.Record), "hunter2") {
		t.Fatalf("stored values are readable: %v %v %v", found, err, gerr)
	}
	saveWeb(t, db, func(s *store.DesiredService) { s.Env["URL"] = next })
	protectWeb(t, db)
	snapshotFor(t, db, nil)
	for range 2 {
		if left, saved := j.restore("web"); left == "" || !saved || !j.rec.Wrote["web"] || env() != old {
			t.Fatalf("restore = %q %v, wrote = %v", left, saved, j.rec.Wrote)
		}
	}
	// Protected after the plan: refused before anything is saved.
	if reason, _ := j.moveApp(a); reason != domainmove.ReasonProtectedEnv || env() != old {
		t.Fatalf("reason = %q", reason)
	}
	snapshotFor(t, db, nil)
	if left, _ := j.restore("web"); left != "" || j.rec.Wrote["web"] {
		t.Fatalf("restore = %q, wrote = %v", left, j.rec.Wrote)
	}
	if _, _, found, _ := db.GetDomainMoveValues(ctx, "mv1", "web"); found {
		t.Error("values kept after they were put back")
	}
}

func TestDomainMoveChangesWaitForTheRunningOne(t *testing.T) {
	rt, _, cookie := moveTestRouter(t)
	domainMoveRunning.Store(rt, "other")
	t.Cleanup(func() { domainMoveRunning.Delete(rt) })
	for _, step := range []string{"resume", "undo"} {
		rec := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/mv1/"+step, `{"as_of":"2000-01-01T00:00:00Z"}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "move_running") {
			t.Errorf("%s = %d %s", step, rec.Code, rec.Body.String())
		}
	}
}

func TestDomainMoveResumeContinuesAnUndo(t *testing.T) {
	for _, status := range []string{domainmove.StatusUndoing, domainmove.StatusAttention} {
		t.Run(status, func(t *testing.T) {
			rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
			j := moveJob(t, rt, db, authedRequest(t, cookie, http.MethodPost, "/api/v1/domains/moves", ""))
			if h := &j.rec.Move.Hosts[0]; !j.addHost(h) {
				t.Fatalf("host = %+v", h)
			}
			// The undo stopped after the variables: they are back, the new host is still attached.
			j.rec.Move.Apps = append(j.rec.Move.Apps, domainmove.AppState{AppPlan: domainmove.AppPlan{App: "web", Variables: []string{"URL"}, Refs: []string{"app.old.com"}}, State: domainmove.StateUndone})
			j.rec.Move.Status, j.rec.Move.Undoing = status, true
			j.save()

			if m := waitMove(t, rt, cookie, "mv1"); !m.Undoing {
				t.Fatalf("the direction is not shown: %+v", m)
			}
			if rec := sdReq(t, rt, cookie, http.MethodPost, "/api/v1/domains/moves/mv1/resume", `{}`); rec.Code != http.StatusAccepted {
				t.Fatalf("resume = %d %s", rec.Code, rec.Body.String())
			}
			m := waitMove(t, rt, cookie, "mv1")
			if m.Status != domainmove.StatusUndone || m.Undoing || !slices.Equal(webDomains(t, db), []string{"app.old.com"}) {
				t.Fatalf("move = %+v, domains = %v", m, webDomains(t, db))
			}
			if _, found, _ := db.GetDomainRedirect(context.Background(), "app.old.com"); found {
				t.Error("the resumed undo set a redirect")
			}
		})
	}
}

func TestDomainMoveNoticesAPasswordChangedOnTheOldHost(t *testing.T) {
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}})
	ctx := context.Background()
	passwords, ok := rt.secrets.(DomainBasicAuthSecrets)
	if !ok {
		t.Fatal("the secrets manager keeps no domain passwords")
	}
	rt.domainBasicAuthSecrets = passwords
	set := func(password string) {
		t.Helper()
		if err := passwords.SetValue(ctx, store.DomainBasicAuthSecretsKey("app.old.com"), store.DomainBasicAuthPasswordEnvKey, password); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetDomainBasicAuth(ctx, "app.old.com", "ops"); err != nil {
		t.Fatal(err)
	}
	set("first")
	j := moveJob(t, rt, db, authedRequest(t, cookie, http.MethodPost, "/api/v1/domains/moves", ""))
	h := &j.rec.Move.Hosts[0]
	if !j.addHost(h) {
		t.Fatalf("host = %+v", h)
	}
	set("second")
	if reason, detail := j.hostDrift(h); reason != domainmove.ReasonNewDiffers || detail != "" {
		t.Fatalf("changed password: %q %q", reason, detail)
	}
	if err := passwords.DeleteAll(ctx, store.DomainBasicAuthSecretsKey("app.old.com")); err != nil {
		t.Fatal(err)
	}
	if reason, _ := j.hostDrift(h); reason != domainmove.ReasonNewDiffers {
		t.Fatalf("unreadable password: %q", reason)
	}
}

func TestDomainMoveUndoLeavesAnAppThatBecameProtected(t *testing.T) {
	const old, next = "https://app.old.com", "https://app.new.io"
	rt, db, cookie := moveTestRouter(t, store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"app.old.com"}, Env: map[string]string{"URL": old}})
	j := moveJob(t, rt, db, authedRequest(t, cookie, http.MethodPost, "/api/v1/domains/moves", ""))
	if err := j.keepWrite("web", domainmove.Write{Before: map[string]string{"URL": old}, After: map[string]string{"URL": next}}); err != nil {
		t.Fatal(err)
	}
	saveWeb(t, db, func(s *store.DesiredService) { s.Env["URL"] = next })
	protectWeb(t, db)
	rt.undoDomainMove(j.r, db, j.rec)
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	a := j.rec.Move.Apps[0]
	if svc.Env["URL"] != next || a.Reason != domainmove.ReasonProtectedEnv || !j.rec.Wrote["web"] || j.rec.Move.Status != domainmove.StatusAttention || !j.rec.Move.Undoing {
		t.Fatalf("app = %+v, move = %+v, URL unchanged = %v", a, j.rec.Move, svc.Env["URL"] == next)
	}
}
