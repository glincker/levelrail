package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

type overviewHubFake struct{ consoleHubFake }

func (overviewHubFake) Status(context.Context) (cloudflarehub.Status, error) {
	return cloudflarehub.Status{Connected: true, Check: &cloudflarehub.Check{Valid: true, AccountID: "acc1"}}, nil
}

const overviewOtherZone = "fedcba9876543210fedcba9876543210"

func resetOverviewCache() {
	cloudflareHubLayer.reset()
	cloudflareOverviewReads.mu.Lock()
	cloudflareOverviewReads.m = nil
	cloudflareOverviewReads.mu.Unlock()
}

// overviewUpstream answers every Cloudflare read with an empty result, or 502 when broken.
func overviewUpstream(t *testing.T, broken bool) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if broken {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":1,"message":"boom"}]}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"success":true,"result":[],"result_info":{"page":1,"total_pages":1}}`)
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
}

func seedOverviewDrift(t *testing.T, db *store.DB) {
	t.Helper()
	ctx, sc, now := context.Background(), cloudflareScope(), time.Now()
	apply := func(kind, id, zone, v string, at time.Time) {
		in := []store.HubInventoryInput{{Kind: kind, ExternalID: id, ZoneID: zone, Name: id, Data: map[string]any{"content": v}, Marked: true}}
		if _, err := db.ApplyHubSync(ctx, sc, kind, in, nil, at); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []struct{ kind, id, zone string }{
		{cloudflarehub.KindDNSRecords, "d1", testZone},
		{cloudflarehub.KindDNSRecords, "d2", overviewOtherZone},
		{cloudflarehub.KindTunnels, "t1", ""},
	} {
		apply(d.kind, d.id, d.zone, "a", now)
		apply(d.kind, d.id, d.zone, "b", now.Add(time.Minute))
	}
}

type overviewBody struct {
	Health struct {
		Status string `json:"status"`
	} `json:"health"`
	Drift struct {
		Total  int            `json:"total"`
		ByKind map[string]int `json:"by_kind"`
	} `json:"drift"`
	Protect struct {
		Posture string `json:"posture"`
	} `json:"protect"`
	Certs struct {
		Expiring []json.RawMessage `json:"expiring"`
		WarnDays int               `json:"warn_days"`
	} `json:"certs"`
	Activity []json.RawMessage `json:"activity"`
}

func fetchCFOverview(t *testing.T, rt *Router, req *http.Request) (int, overviewBody, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	var out overviewBody
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func TestCloudflareOverviewRootEmptyArraysAndWarnDays(t *testing.T) {
	resetOverviewCache()
	overviewUpstream(t, false)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = overviewHubFake{}
	cookie := loginTestSession(t, rt, db)
	seedOverviewDrift(t, db)
	code, out, raw := fetchCFOverview(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/cloudflare/overview", ""))
	if code != http.StatusOK || out.Health.Status != "ok" || out.Drift.Total != 3 || out.Drift.ByKind["dns"] != 2 || out.Drift.ByKind["tunnel"] != 1 || out.Certs.WarnDays != 30 {
		t.Fatalf("overview = %d %s", code, raw)
	}
	for _, f := range []string{`"expiring":[]`, `"activity":[`} {
		if !strings.Contains(raw, f) || strings.Contains(raw, "null") && !strings.Contains(raw, `"expires_at":null`) && !strings.Contains(raw, `"last_sync_at":null`) {
			t.Fatalf("want %s and no null slices: %s", f, raw)
		}
	}
}

func TestCloudflareOverviewDegradedSource(t *testing.T) {
	resetOverviewCache()
	overviewUpstream(t, true)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = overviewHubFake{}
	cookie := loginTestSession(t, rt, db)
	seedOverviewDrift(t, db)
	code, out, raw := fetchCFOverview(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/cloudflare/overview", ""))
	if code != http.StatusOK || out.Health.Status != "degraded" || out.Drift.Total != 3 || out.Certs.Expiring == nil {
		t.Fatalf("a failing certificate source must degrade, not fail: %d %s", code, raw)
	}
}

func TestCloudflareOverviewVisibilityFiltering(t *testing.T) {
	resetOverviewCache()
	overviewUpstream(t, false)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = overviewHubFake{}
	bootstrapTestAdmin(t, db)
	seedOverviewDrift(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	const plain = "overview-member-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_ov", Name: "t", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	call := func() (int, overviewBody, string) {
		resetOverviewCache()
		return fetchCFOverview(t, rt, bearerRequest(http.MethodGet, "/api/v1/cloudflare/overview", "", plain))
	}
	if code, _, _ := call(); code != http.StatusNotFound {
		t.Fatalf("a caller with no grant has no standing, want 404, got %d", code)
	}
	grant := store.CloudflareGrant{ID: "cfg_ov", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "zone:" + testZone, Actions: []string{store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}
	if err := db.CreateCloudflareGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	code, out, raw := call()
	if code != http.StatusOK || out.Drift.ByKind["dns"] != 1 || out.Drift.ByKind["tunnel"] != 0 || out.Drift.Total != 1 || out.Protect.Posture != "unknown" || len(out.Activity) != 0 {
		t.Fatalf("a zone view grant sees only its zone drift and empty sections: %d %s", code, raw)
	}
	if err := db.DeleteCloudflareGrant(ctx, grant.OrgID, grant.ID); err != nil {
		t.Fatal(err)
	}
	grant.ID, grant.Scope = "cfg_ov2", "account/area:tunnels"
	if err := db.CreateCloudflareGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	if code, out, raw = call(); code != http.StatusOK || out.Drift.ByKind["dns"] != 0 || out.Drift.ByKind["tunnel"] != 1 || out.Drift.Total != 1 || out.Certs.Expiring == nil {
		t.Fatalf("a tunnels view grant sees only tunnel drift: %d %s", code, raw)
	}
}

type overviewCountingPolicies struct {
	PolicyStore
	calls int
}

func (c *overviewCountingPolicies) ListPoliciesForPrincipal(ctx context.Context, ptype, pid string) ([]store.Policy, error) {
	c.calls++
	return c.PolicyStore.ListPoliciesForPrincipal(ctx, ptype, pid)
}

func TestCloudflareOverviewAccountDenyAndPolicyLoadOnce(t *testing.T) {
	resetOverviewCache()
	overviewUpstream(t, false)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = overviewHubFake{}
	bootstrapTestAdmin(t, db)
	seedOverviewDrift(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	const plain = "overview-deny-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_ovd", Name: "t", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	grant := store.CloudflareGrant{ID: "cfg_ovd", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:tunnels", Actions: []string{store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}
	if err := db.CreateCloudflareGrant(ctx, grant); err != nil {
		t.Fatal(err)
	}
	counter := &overviewCountingPolicies{PolicyStore: rt.policies}
	rt.policies = counter
	code, _, raw := fetchCFOverview(t, rt, bearerRequest(http.MethodGet, "/api/v1/cloudflare/overview", "", plain))
	if code != http.StatusOK {
		t.Fatalf("grant holder = %d %s", code, raw)
	}
	if counter.calls > 2 {
		t.Fatalf("policies must load once per request (token plus owner), got %d lookups", counter.calls)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_ovd", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["read"],"Resource":["cloudflare:account"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_ovd", "pol_ovd", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	resetOverviewCache()
	if code, _, raw = fetchCFOverview(t, rt, bearerRequest(http.MethodGet, "/api/v1/cloudflare/overview", "", plain)); code != http.StatusNotFound {
		t.Fatalf("an account-wide deny must hide the overview, got %d %s", code, raw)
	}
}
