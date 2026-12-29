package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/appaddr"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type fakeNetworkEnforcer struct{ err error }

func (fakeNetworkEnforcer) Name() string { return "fake-networks" }

func (e fakeNetworkEnforcer) Reconcile(context.Context) (reconcile.Result, error) {
	return reconcile.Result{}, e.err
}

func addressFixture(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.SetPrivateNetworks(PrivateNetworkConfig{Store: db, Enforcer: fakeNetworkEnforcer{}})
	ctx := context.Background()
	for name, svc := range map[string]store.DesiredService{
		"web": {Port: 3000, Env: map[string]string{"API_URL": "http://user:hunter2@api:3000/private-path"}}, //nolint:gosec // G101: a made-up URL the redaction is tested with
		"api": {Port: 8080},
	} {
		if err := db.SaveApp(ctx, store.App{ID: name, Name: name, CreatedAt: "2026-08-14T00:00:00Z", UpdatedAt: "2026-08-14T00:00:00Z"}); err != nil {
			t.Fatalf("SaveApp %s: %v", name, err)
		}
		svc.Name, svc.AppID, svc.Image, svc.ExecEnabled = name, name, "nginx", true
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatalf("SaveDesiredService %s: %v", name, err)
		}
	}
	return rt, db, cookie
}

func addressCall[T any](t *testing.T, rt *Router, req *http.Request, want int) T {
	t.Helper()
	w := httptest.NewRecorder()
	rt.Handler().ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s = %d %s, want %d", req.Method, req.URL.Path, w.Code, w.Body.String(), want)
	}
	if strings.Contains(w.Body.String(), "hunter2") || strings.Contains(w.Body.String(), "private-path") {
		t.Fatalf("answer leaks the value: %s", w.Body.String())
	}
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func apiURLOf(t *testing.T, db *store.DB) string {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService: %v", err)
	}
	return svc.Env["API_URL"]
}

func TestAppAddresses_Detect(t *testing.T) {
	rt, _, cookie := addressFixture(t)
	got := addressCall[apiclient.AppAddressList](t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/private-networks/addresses", ""), http.StatusOK)
	if len(got.Findings) != 1 {
		t.Fatalf("findings = %+v", got.Findings)
	}
	f := got.Findings[0]
	if f.App != "web" || f.Target != "api" || f.Kind != "wrong_port" || f.NewAddr != nil || f.Rule == nil || f.Check != "" {
		t.Fatalf("finding = %+v", f)
	}
}

const addressFixPath = "/api/v1/apps/web/addresses/fix"

func addressFindingFor(t *testing.T, rt *Router, cookie *http.Cookie, key string) apiclient.AppAddressFinding {
	t.Helper()
	list := addressCall[apiclient.AppAddressList](t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/private-networks/addresses?app=web", ""), http.StatusOK)
	for _, f := range list.Findings {
		if f.Key == key {
			return f
		}
	}
	t.Fatalf("no finding for %s in %+v", key, list.Findings)
	return apiclient.AppAddressFinding{}
}

func addressFixBody(t *testing.T, id, hash string, dryRun bool) string {
	t.Helper()
	b, err := json.Marshal(apiclient.AppAddressFixRequest{IDs: []string{id}, PlanHash: hash, DryRun: &dryRun})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func addressPlan(t *testing.T, rt *Router, cookie *http.Cookie, id string) apiclient.AppAddressFixResult {
	t.Helper()
	return addressCall[apiclient.AppAddressFixResult](t, rt, authedRequest(t, cookie, http.MethodPost, addressFixPath, addressFixBody(t, id, "", true)), http.StatusOK)
}

func addressApply(t *testing.T, rt *Router, cookie *http.Cookie, id string) apiclient.AppAddressFixResult {
	t.Helper()
	plan := addressPlan(t, rt, cookie, id)
	return addressCall[apiclient.AppAddressFixResult](t, rt, authedRequest(t, cookie, http.MethodPost, addressFixPath, addressFixBody(t, id, plan.PlanHash, false)), http.StatusOK)
}

func addressRules(t *testing.T, db *store.DB) []store.PrivateNetworkRule {
	t.Helper()
	rules, err := db.ListPrivateNetworkRules(context.Background())
	if err != nil {
		t.Fatalf("ListPrivateNetworkRules: %v", err)
	}
	return rules
}

func connectAddressApps(t *testing.T, db *store.DB) {
	t.Helper()
	if err := db.SavePrivateNetworkRule(context.Background(), store.PrivateNetworkRule{ID: "r1", FromApp: "web", ToApp: "api", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("SavePrivateNetworkRule: %v", err)
	}
}

func setWebEnv(t *testing.T, db *store.DB, env map[string]string) {
	t.Helper()
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("GetDesiredService: %v", err)
	}
	svc.Env = env
	if err := db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatalf("SaveDesiredService: %v", err)
	}
}

func TestAppAddresses_FixAddsRuleThenPort(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	ctx := context.Background()
	before := apiURLOf(t, db)
	id := addressFindingFor(t, rt, cookie, "API_URL").ID

	plan := addressPlan(t, rt, cookie, id)
	addressCall[codedError](t, rt, authedRequest(t, cookie, http.MethodPost, addressFixPath, addressFixBody(t, id, "stale", false)), http.StatusConflict)
	if len(addressRules(t, db)) != 0 || plan.Items[0].Status != addressFixPlanned {
		t.Fatalf("plan = %+v, rules %+v", plan, addressRules(t, db))
	}
	done := addressApply(t, rt, cookie, id)
	rules := addressRules(t, db)
	if done.Items[0].Status != addressFixCheckAgain || done.Restarted || apiURLOf(t, db) != before || len(rules) != 1 || rules[0].FromApp != "web" || rules[0].ToApp != "api" {
		t.Fatalf("rule fix = %+v, rules %+v, value %q", done, rules, apiURLOf(t, db))
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("ListAuditEntries: %v", err)
	}
	audited := false
	for _, e := range entries {
		audited = audited || e.Action == auditActionAddressRule && strings.Contains(e.Detail, rules[0].ID) && strings.Contains(e.Detail, `"from":"web"`) && strings.Contains(e.Detail, `"to":"api"`)
	}
	if !audited {
		t.Fatal("the added rule has no audit row")
	}

	// The app may listen on 3000 without declaring it, so only a failed check allows the rewrite.
	f := addressFindingFor(t, rt, cookie, "API_URL")
	if f.Fixable || f.NoFix != addressNoFixCheckFirst {
		t.Fatalf("unchecked port = %+v", f)
	}
	if got := addressApply(t, rt, cookie, f.ID); got.Items[0].Status != addressFixRefused || apiURLOf(t, db) != before {
		t.Fatalf("unchecked fix = %+v", got)
	}
	// An old failure does not count either.
	rt.addressChecks.set(f.ID, addressCheckFailed)
	rt.addressChecks.results[f.ID] = addressCheckResult{outcome: addressCheckFailed, at: time.Now().Add(-2 * defaultAddressCheckTTL)}
	if old := addressFindingFor(t, rt, cookie, "API_URL"); old.Fixable || old.NoFix != addressNoFixCheckFirst || old.Check != "" {
		t.Fatalf("expired check = %+v", old)
	}
	rt.addressChecks.set(f.ID, addressCheckFailed)
	done = addressApply(t, rt, cookie, f.ID)
	if done.Items[0].Status != addressFixFixed || !done.Restarted || done.RebuildRequired || apiURLOf(t, db) != "http://user:hunter2@api:8080/private-path" { //nolint:gosec // G101: made-up credentials the redaction is tested with
		t.Fatalf("port fix = %+v, value %q", done, apiURLOf(t, db))
	}
}

func TestAppAddresses_RuleNeedsRootAndAgentLimits(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	ctx := context.Background()
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "writer", Name: "writer", TokenHash: hashToken("writer-plain"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatalf("SaveAPIToken: %v", err)
	}
	agent, _, err := MintAgentAPIToken(ctx, db, "agent-root", []string{AbilityRoot}, nil, agentIdentity{Name: "helper"}, "")
	if err != nil {
		t.Fatal(err)
	}
	id := addressFindingFor(t, rt, cookie, "API_URL").ID
	for _, token := range []string{"writer-plain", agent} {
		plan := addressCall[apiclient.AppAddressFixResult](t, rt, bearerRequest(http.MethodPost, addressFixPath, addressFixBody(t, id, "", true), token), http.StatusOK)
		got := addressCall[apiclient.AppAddressFixResult](t, rt, bearerRequest(http.MethodPost, addressFixPath, addressFixBody(t, id, plan.PlanHash, false), token), http.StatusOK)
		if got.Items[0].Status != addressFixRefused || got.Items[0].Reason != addressRefusedNeedsRoot || got.Items[0].Command == "" || len(addressRules(t, db)) != 0 {
			t.Fatalf("fix = %+v, rules %+v", got.Items, addressRules(t, db))
		}
	}
	// The app is in the path, so the environment limit of the agent applies.
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	rt.aiControlCache.invalidate()
	if w := gateDo(rt, http.MethodPost, addressFixPath, agent, addressFixBody(t, id, "", true)); w.Code != http.StatusForbidden {
		t.Fatalf("fix outside the allowed environments = %d %s", w.Code, w.Body.String())
	}
	req := agentRequest{Ability: AbilityRead, Method: http.MethodGet, Pattern: "GET /api/v1/private-networks/addresses"}
	if reason, err := rt.agentProductionRefusal(ctx, &store.APIToken{AgentID: "agt_x"}, req); err != nil || reason == "" {
		t.Fatalf("list for an agent without production reach = %q, %v", reason, err)
	}
}

func TestAppAddresses_FixRefusedInProtectedEnvironment(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	ctx := context.Background()
	connectAddressApps(t, db)
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}
	before := apiURLOf(t, db)
	f := addressFindingFor(t, rt, cookie, "API_URL")
	rt.addressChecks.set(f.ID, addressCheckFailed)
	plan := addressPlan(t, rt, cookie, f.ID)
	if plan.Items[0].Status != addressFixPlanned {
		t.Fatalf("plan = %+v", plan)
	}
	addressCall[codedError](t, rt, authedRequest(t, cookie, http.MethodPost, addressFixPath, addressFixBody(t, f.ID, plan.PlanHash, false)), http.StatusConflict)
	if got := apiURLOf(t, db); got != before {
		t.Fatalf("value changed without approval: %q", got)
	}
}

func TestAppAddresses_SecretsAreNotRead(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	setWebEnv(t, db, map[string]string{"API_AUTH": "admin:12345", "BACKEND_URL": "http://hidden-host:3000"})
	if err := db.SaveAppEnvSettings(context.Background(), store.AppEnvSettings{AppName: "web", SensitiveOverrides: map[string]bool{"BACKEND_URL": true}}); err != nil {
		t.Fatal(err)
	}
	got := addressCall[apiclient.AppAddressList](t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/private-networks/addresses", ""), http.StatusOK)
	if len(got.Findings) != 0 || len(got.NotChecked) != 2 || got.NotChecked[0].Key != "API_AUTH" || got.NotChecked[1].Key != "BACKEND_URL" {
		t.Fatalf("list = %+v", got)
	}
}

func TestAppAddresses_BuildTimeValueNeedsRebuild(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	ctx := context.Background()
	api, err := db.GetDesiredService(ctx, "api")
	if err != nil {
		t.Fatal(err)
	}
	api.Domains = []string{"api.example.com"}
	if err := db.SaveDesiredService(ctx, *api); err != nil {
		t.Fatal(err)
	}
	setWebEnv(t, db, map[string]string{"PUBLIC_API_URL": "http://api:8080"})
	if maybe := addressApply(t, rt, cookie, addressFindingFor(t, rt, cookie, "PUBLIC_API_URL").ID); maybe.Items[0].Status != addressFixMaybeRebuild || !maybe.Restarted {
		t.Fatalf("fix = %+v", maybe)
	}
	setWebEnv(t, db, map[string]string{"NEXT_PUBLIC_API_URL": "http://api:8080"})
	done := addressApply(t, rt, cookie, addressFindingFor(t, rt, cookie, "NEXT_PUBLIC_API_URL").ID)
	if done.Items[0].Status != addressFixRebuild || !done.RebuildRequired || done.Restarted {
		t.Fatalf("fix = %+v", done)
	}
}

func TestAppAddresses_LimitedRootTokenCannotAddRules(t *testing.T) {
	for _, denied := range []bool{false, true} {
		for _, project := range []string{"", projA} {
			f := newTeamFixture(t)
			ctx := context.Background()
			f.rt.SetPrivateNetworks(PrivateNetworkConfig{Store: f.db, Enforcer: fakeNetworkEnforcer{}})
			for name, svc := range map[string]store.DesiredService{
				"web": {Port: 3000, Env: map[string]string{"API_URL": "http://api:8080"}},
				"api": {Port: 8080},
			} {
				if err := f.db.SaveApp(ctx, store.App{ID: name, Name: name, CreatedAt: "2026-08-14T00:00:00Z", UpdatedAt: "2026-08-14T00:00:00Z"}); err != nil {
					t.Fatal(err)
				}
				svc.Name, svc.AppID, svc.Image = name, name, "nginx"
				if err := f.db.SaveDesiredService(ctx, svc); err != nil {
					t.Fatal(err)
				}
				if err := f.db.UpdateServiceProject(ctx, name, projA); err != nil {
					t.Fatal(err)
				}
			}
			if denied {
				if err := f.db.SavePrivateNetwork(ctx, store.PrivateNetwork{ID: "n1", Name: "closed", DefaultDeny: true, CreatedAt: "2026-08-14T00:00:00Z", Members: []string{"api"}}); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok-root-a", Name: "root-a", TokenHash: hashToken("limited-root"), Abilities: []string{AbilityRoot}}); err != nil {
				t.Fatal(err)
			}
			if err := f.db.SetAPITokenScope(ctx, store.APITokenScope{TokenID: "tok-root-a", TeamID: teamA, ProjectID: project, Role: store.TeamRoleOwner}); err != nil {
				t.Fatal(err)
			}
			w, err := f.rt.loadAddressWorld(ctx)
			if err != nil {
				t.Fatal(err)
			}
			id := ""
			for _, finding := range appaddr.Analyze(w.world) {
				if finding.App == "web" && finding.NeedsRule {
					id = finding.ID
				}
			}
			if id == "" {
				t.Fatal("no finding needs a rule")
			}
			plan := addressCall[apiclient.AppAddressFixResult](t, f.rt, bearerRequest(http.MethodPost, addressFixPath, addressFixBody(t, id, "", true), "limited-root"), http.StatusOK)
			got := addressCall[apiclient.AppAddressFixResult](t, f.rt, bearerRequest(http.MethodPost, addressFixPath, addressFixBody(t, id, plan.PlanHash, false), "limited-root"), http.StatusOK)
			if got.Items[0].Status != addressFixRefused || got.Items[0].Reason != addressRefusedNeedsRoot || len(addressRules(t, f.db)) != 0 {
				t.Fatalf("default deny %v, project %q: fix = %+v, rules %+v", denied, project, got.Items, addressRules(t, f.db))
			}
		}
	}
}

func TestAppAddresses_RuleNotAppliedFails(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	rt.SetPrivateNetworks(PrivateNetworkConfig{Store: db, Enforcer: fakeNetworkEnforcer{err: errors.New("docker is down")}})
	done := addressApply(t, rt, cookie, addressFindingFor(t, rt, cookie, "API_URL").ID)
	if done.Items[0].Status != addressFixFailed || done.Items[0].Reason != addressFailedNotApplied || len(addressRules(t, db)) != 0 {
		t.Fatalf("fix = %+v, rules %+v", done, addressRules(t, db))
	}
}

type failingRuleStore struct {
	PrivateNetworkStore
	to string
}

func (s failingRuleStore) SavePrivateNetworkRule(ctx context.Context, rule store.PrivateNetworkRule) error {
	if rule.ToApp == s.to {
		return errors.New("save failed")
	}
	return s.PrivateNetworkStore.SavePrivateNetworkRule(ctx, rule)
}

func TestAddAddressRules_OneFailureFailsTheWholeKey(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	rt.SetPrivateNetworks(PrivateNetworkConfig{Store: failingRuleStore{db, "worker"}, Enforcer: fakeNetworkEnforcer{}})
	var steps []addressFixStep
	for _, target := range []string{"api", "worker"} {
		steps = append(steps, addressFixStep{
			finding: appaddr.Finding{Key: "UPSTREAMS", AppID: "web", TargetAppID: target, NeedsRule: true},
			item:    apiclient.AppAddressFixItem{Status: addressFixPlanned},
		})
	}
	set := map[string]string{"UPSTREAMS": "x"}
	kept := rt.addAddressRules(authedRequest(t, cookie, http.MethodPost, addressFixPath, "{}"), "web", set, steps)
	if len(kept) != 0 || len(set) != 0 || len(addressRules(t, db)) != 0 || steps[0].item.Status != addressFixFailed || steps[1].item.Status != addressFixFailed {
		t.Fatalf("kept %v, set %v, steps %+v", kept, set, steps)
	}
}

func TestDropAddressRules_CallerGone(t *testing.T) {
	rt, db, cookie := addressFixture(t)
	connectAddressApps(t, db)
	req := authedRequest(t, cookie, http.MethodPost, addressFixPath, "{}")
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	rt.dropAddressRules(req.WithContext(ctx), "web", []string{"r1"})
	if rules := addressRules(t, db); len(rules) != 0 {
		t.Fatalf("rules left behind: %+v", rules)
	}
}

func TestAddressPlanHash_IsKeyed(t *testing.T) {
	env := map[string]string{"API_URL": "http://api:3000"}
	steps := []addressFixStep{{finding: appaddr.Finding{ID: "f", Key: "API_URL"}}}
	if addressPlanHash([]byte("a"), "web", 1, env, steps) == addressPlanHash([]byte("b"), "web", 1, env, steps) {
		t.Fatal("the hash does not depend on the server key")
	}
}

type refusingProbeRuntime struct{ docker.Runtime }

func (refusingProbeRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return &docker.ContainerState{ID: "c1", Running: true}, nil
}

func (refusingProbeRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	if cmd[0] == "nc" {
		return io.NopCloser(iotest.ErrReader(&docker.ExecExitError{ExitCode: 1})), nil
	}
	return io.NopCloser(strings.NewReader("")), nil
}

func TestAppAddresses_CheckConfirmsForAttention(t *testing.T) {
	rt, _, cookie := addressFixture(t)
	WithExecRuntime(func(string) (docker.Runtime, error) { return refusingProbeRuntime{}, nil })(rt)
	abilities := []string{AbilityRead}
	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/attention/feed", "")
	if items := rt.appAddressAttention(req, abilities); len(items) != 0 {
		t.Fatalf("unchecked finding reported: %+v", items)
	}
	got := addressCall[apiclient.AppAddressList](t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/private-networks/addresses/check", `{}`), http.StatusOK)
	if len(got.Findings) != 1 || got.Findings[0].Check != addressCheckFailed {
		t.Fatalf("check = %+v", got.Findings)
	}
	if items := rt.appAddressAttention(req, abilities); len(items) != 1 || items[0].Subject != "web" {
		t.Fatalf("attention = %+v", items)
	}
}

func TestAppAddresses_CheckStopsAtTheTotalBudget(t *testing.T) {
	t.Setenv(envAddressCheckBudget, "1ns")
	rt, _, cookie := addressFixture(t)
	// The setting's own range starts at 1s; without the service the seed applies as is.
	rt.runtimeSettings = nil
	WithExecRuntime(func(string) (docker.Runtime, error) { return refusingProbeRuntime{}, nil })(rt)
	got := addressCall[apiclient.AppAddressList](t, rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/private-networks/addresses/check", `{}`), http.StatusOK)
	if len(got.Findings) != 1 || got.Findings[0].Check != addressCheckNotChecked {
		t.Fatalf("check = %+v", got.Findings)
	}
}

func TestAppAddresses_UnknownAppIsNotFound(t *testing.T) {
	t.Parallel()
	rt, _, cookie := addressFixture(t)
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/api/v1/private-networks/addresses?app=nosuchapp", nil),
		httptest.NewRequest(http.MethodPost, "/api/v1/private-networks/addresses/check", strings.NewReader(`{"app":"nosuchapp"}`)),
	} {
		req.AddCookie(cookie)
		addressCall[map[string]any](t, rt, req, http.StatusNotFound)
	}
}

func TestAppAddresses_CheckRefusalSaysWhatItNeeds(t *testing.T) {
	t.Parallel()
	rt, db, _ := addressFixture(t)
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "writer", Name: "writer", TokenHash: hashToken("writer-plain"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatalf("SaveAPIToken: %v", err)
	}
	w := gateDo(rt, http.MethodPost, "/api/v1/private-networks/addresses/check", "writer-plain", `{}`)
	if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "needs root") || !strings.Contains(w.Body.String(), addressCheckNeedsRoot[:40]) {
		t.Fatalf("check = %d %s", w.Code, w.Body.String())
	}
}
