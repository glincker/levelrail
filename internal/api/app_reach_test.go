package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/appreach"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/store"
)

type reachHarness struct {
	t  *testing.T
	rt *Router
	c  *http.Cookie
}

func (h reachHarness) get(path string, status int, out any) {
	h.t.Helper()
	rec := doPolicy(h.t, h.rt, h.c, http.MethodGet, path, "")
	if rec.Code != status {
		h.t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h reachHarness) plan(q url.Values) reachPlanResource {
	h.t.Helper()
	var p reachPlanResource
	h.get("/api/v1/apps/web/reach/plan?"+q.Encode(), http.StatusOK, &p)
	return p
}

// apply makes the planned calls through the public routes, as the dashboard and the CLI do.
func (h reachHarness) apply(p reachPlanResource) {
	h.t.Helper()
	if p.Blocked != "" {
		h.t.Fatalf("plan is blocked: %s", p.Blocked)
	}
	for _, s := range p.Steps {
		switch s.Kind {
		case reachStepCreateRule:
			raw, _ := json.Marshal(s.Rule)
			if rec := fwCall(h.t, h.rt, h.c, http.MethodPost, "/rules", string(raw)); rec.Code != http.StatusCreated {
				h.t.Fatalf("create rule = %d %s", rec.Code, rec.Body.String())
			}
		case reachStepDeleteRule:
			if rec := fwCall(h.t, h.rt, h.c, http.MethodDelete, "/rules/"+s.RuleID, ""); rec.Code != http.StatusNoContent {
				h.t.Fatalf("delete rule = %d", rec.Code)
			}
		default:
			h.t.Fatalf("unexpected step %q", s.Kind)
		}
	}
}

func (h reachHarness) lets(host, path, ip string) bool {
	v := h.rt.edgeFW.engine.Evaluate(&edgefw.Request{Method: "GET", Host: host, Path: path, IP: netip.MustParseAddr(ip)}, time.Now())
	return v.Action != edgefw.ActionDeny
}

func newReachHarness(t *testing.T) reachHarness {
	t.Helper()
	prev := hostInterfaceAddrs
	hostInterfaceAddrs = func() map[string][]net.IP { return map[string][]net.IP{"eth0": {net.ParseIP("203.0.113.9")}} }
	t.Cleanup(func() { hostInterfaceAddrs = prev })
	rt, c := fwRouter(t)
	port := 24000
	for _, svc := range []store.DesiredService{
		{Name: "web", Image: "i:1", Port: 3000, Domains: []string{"web.example.com", "www.example.com"}, HostPort: &port, BindAddress: "public"},
		{Name: "other", Image: "i:1", Port: 3000, Domains: []string{"other.example.com"}},
	} {
		if err := rt.apps.SaveDesiredService(t.Context(), svc); err != nil {
			t.Fatal(err)
		}
	}
	return reachHarness{t, rt, c}
}

func TestAppReach_LocalPresetAppliesAndUndoes(t *testing.T) {
	h := newReachHarness(t)
	var before appReachResource
	h.get("/api/v1/apps/web/reach", http.StatusOK, &before)
	if before.Current.Preset != appreach.PresetPublic || before.Domains[0].Reach != appreach.ReachInternet {
		t.Fatalf("before = %+v", before)
	}
	if len(before.Ports) != 1 || !before.Ports[0].SkipsFirewall {
		t.Fatalf("the published port must be flagged as skipping the firewall: %+v", before.Ports)
	}

	// The test client is 192.0.2.1, outside the local ranges, so it must be kept in.
	p := h.plan(url.Values{"preset": {"local"}, "open_path": {"/hooks/*"}})
	if !p.CallerAdded || !slices.Contains(p.Warnings, reachWarnPorts) {
		t.Fatalf("plan = %+v", p)
	}
	if n := len(h.ownRules()); n != 0 {
		t.Fatalf("planning wrote %d rules", n)
	}
	h.apply(p)
	for _, c := range []struct {
		host, path, ip string
		want           bool
	}{
		{"web.example.com", "/", "192.168.1.20", true},
		{"www.example.com", "/", "192.168.1.20", true},
		{"web.example.com", "/", "192.0.2.1", true},
		{"web.example.com", "/", "198.51.100.7", false},
		{"www.example.com", "/", "198.51.100.7", false},
		// An absolute request line can carry an empty path.
		{"web.example.com", "", "198.51.100.7", false},
		{"web.example.com", "", "2001:db8::1", false},
		{"web.example.com", "/hooks/stripe", "198.51.100.7", true},
		{"web.example.com", "/hooks/../admin", "198.51.100.7", false},
		{"other.example.com", "/", "198.51.100.7", true},
	} {
		if got := h.lets(c.host, c.path, c.ip); got != c.want {
			t.Errorf("%s%s from %s allowed = %v, want %v", c.host, c.path, c.ip, got, c.want)
		}
	}
	if again := h.plan(url.Values{"preset": {"local"}, "open_path": {"/hooks/*"}}); !again.Unchanged {
		t.Errorf("the same preset again wants %d steps", len(again.Steps))
	}

	h.apply(h.plan(url.Values{"preset": {string(p.Undo.Preset)}, "sign_in": {"false"}}))
	if !h.lets("web.example.com", "/", "198.51.100.7") || len(h.ownRules()) != 0 {
		t.Error("undo left the app restricted")
	}
}

func (h reachHarness) ownRules() []edgefw.Rule {
	h.t.Helper()
	rules, err := h.rt.edgeFW.loadRules(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return appreach.Owned(rules, "web")
}

func TestAppReach_RefusesUnsafePresets(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*testing.T, *Router)
		query url.Values
		want  string
	}{
		{"caller shut out", nil, url.Values{"preset": {"local"}, "allow_caller": {"false"}}, reachBlockedLockout},
		{"local instance", func(t *testing.T, _ *Router) { t.Setenv("APP_LOCAL_MODE", "true") }, url.Values{"preset": {"local"}}, reachBlockedLocal},
		{"proxy hides visitors", func(t *testing.T, rt *Router) {
			s, err := rt.ingressSettings.GetIngressSettings(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			s.TLSTerminatedUpstream = true
			if err := rt.ingressSettings.UpdateIngressSettings(t.Context(), s); err != nil {
				t.Fatal(err)
			}
		}, url.Values{"preset": {"addresses"}, "address": {"198.51.100.0/24"}}, reachBlockedProxy},
		{"dashboard domain", func(t *testing.T, rt *Router) {
			s, err := rt.ingressSettings.GetIngressSettings(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			s.PrimaryDomain = "web.example.com"
			if err := rt.ingressSettings.UpdateIngressSettings(t.Context(), s); err != nil {
				t.Fatal(err)
			}
		}, url.Values{"preset": {"local"}}, reachBlockedDashboard},
		{"sign-in without a dashboard domain", nil, url.Values{"preset": {"login"}}, reachBlockedSignIn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newReachHarness(t)
			if tc.setup != nil {
				tc.setup(t, h.rt)
			}
			if p := h.plan(tc.query); p.Blocked != tc.want || len(p.Steps) != 0 {
				t.Fatalf("blocked = %q with %d steps, want %q", p.Blocked, len(p.Steps), tc.want)
			}
		})
	}
	h := newReachHarness(t)
	h.get("/api/v1/apps/web/reach/plan?preset=addresses&address=0.0.0.0/0", http.StatusBadRequest, nil)
	h.get("/api/v1/apps/web/reach/plan?preset=local&open_path=/", http.StatusBadRequest, nil)
}

func TestFirewallProtection_NamesWhatItCanSee(t *testing.T) {
	h := newReachHarness(t)
	goos, in := protectionGOOS, protectionInContainer
	t.Cleanup(func() { protectionGOOS, protectionInContainer = goos, in })
	protectionGOOS, protectionInContainer = "darwin", func() bool { return false }
	var res protectionResource
	h.get("/api/v1/firewall/protection", http.StatusOK, &res)
	if res.HostFirewall.Supported || res.OpenPorts != 1 || res.ClientAddresses != clientAddrsReal {
		t.Fatalf("protection = %+v", res)
	}
}

func TestAppReach_RefusesWhenVisitorsHideBehindThisServer(t *testing.T) {
	seen := func(host, ip string) func(*Router) {
		return func(rt *Router) {
			rt.edgeFW.engine.Record(&edgefw.Request{Host: host, Path: "/", IP: netip.MustParseAddr(ip)}, edgefw.OutcomeAllowed, edgefw.ReasonNone, time.Now())
		}
	}
	networks := func(rt *Router) {
		rt.dockerPinger = &fakeNetAdmin{usage: docker.PoolUsage{Pool: "10.88.0.0/14", Enabled: true}, details: []docker.NetworkDetail{
			{Name: "tunnel", Driver: "bridge", Subnets: []string{"10.88.3.0/24"}},
			{Name: "lan", Driver: "macvlan", Subnets: []string{"192.168.1.0/24"}},
		}}
	}
	for _, tc := range []struct {
		name, caller string
		setup        []func(*Router)
		want         string
	}{
		{"loopback caller", "127.0.0.1", nil, reachBlockedHidden},
		{"loopback caller over IPv6", "::1", nil, reachBlockedHidden},
		{"docker bridge caller", "172.17.0.1", nil, reachBlockedHidden},
		{"connector caller", "10.88.3.2", []func(*Router){networks}, reachBlockedHidden},
		{"caller on a macvlan network", "192.168.1.20", []func(*Router){networks}, ""},
		{"loopback visitor of any domain", "192.0.2.1", []func(*Router){seen("other.example.com", "127.0.0.1")}, reachBlockedHidden},
		{"proxy container in front of the app", "192.0.2.1", []func(*Router){networks, seen("web.example.com", "10.88.3.2")}, reachBlockedHidden},
		{"container calling another app", "192.0.2.1", []func(*Router){networks, seen("other.example.com", "10.88.3.2")}, ""},
		{"ordinary visitor", "192.0.2.1", []func(*Router){seen("web.example.com", "198.51.100.7")}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newReachHarness(t)
			for _, f := range tc.setup {
				f(h.rt)
			}
			for _, q := range []string{"preset=local", "preset=addresses&address=203.0.113.0/24"} {
				r := authedRequest(t, h.c, http.MethodGet, "/api/v1/apps/web/reach/plan?"+q, "")
				r.RemoteAddr = net.JoinHostPort(tc.caller, "4000")
				rec := httptest.NewRecorder()
				h.rt.Handler().ServeHTTP(rec, r)
				var p reachPlanResource
				if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusOK {
					t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
				}
				if p.Blocked != tc.want || (tc.want != "" && (p.CallerAdded || len(p.Steps) != 0)) {
					t.Errorf("%s: blocked = %q, caller added = %v, %d steps, want %q", q, p.Blocked, p.CallerAdded, len(p.Steps), tc.want)
				}
			}
		})
	}
}

func TestAppReach_LoginNeedsADomainEvenWhenAlreadyOn(t *testing.T) {
	f := newLoginGateFixture(t)
	f.putLoginGate(`{"enabled":true}`, http.StatusOK)
	h := reachHarness{t, f.rt, f.cookie}
	if p := h.plan(url.Values{"preset": {"login"}}); p.Blocked != "" || !p.Unchanged {
		t.Fatalf("with domains: blocked = %q, unchanged = %v", p.Blocked, p.Unchanged)
	}
	if err := f.db.SaveDesiredService(t.Context(), store.DesiredService{Name: "web", Image: "img:v1", Port: 8080}); err != nil {
		t.Fatal(err)
	}
	if p := h.plan(url.Values{"preset": {"login"}}); p.Blocked != reachBlockedNoDomain {
		t.Fatalf("without domains: blocked = %q, want %q", p.Blocked, reachBlockedNoDomain)
	}
}

func TestAppReach_HidesAddressesOfRulesForOtherHosts(t *testing.T) {
	h := newReachHarness(t)
	allow := func(scope, ip string) edgefw.Rule {
		return edgefw.Rule{Name: "allow " + ip, Scope: scope, Enabled: true, Action: edgefw.ActionAllow,
			Conditions: []edgefw.Condition{{Field: edgefw.FieldIP, Op: edgefw.OpInCIDR, Value: ip}}}
	}
	rules := []edgefw.Rule{allow("", "198.51.100.7"), allow("", "198.51.100.8"),
		allow("other.example.com", "198.51.100.7"), allow("web.example.com", "198.51.100.8")}
	rules = append(rules, appreach.Spec{Preset: appreach.PresetAddresses}.Rules("web", "web.example.com")...)
	for _, r := range rules {
		raw, _ := json.Marshal(r)
		if rec := fwCall(t, h.rt, h.c, http.MethodPost, "/rules", string(raw)); rec.Code != http.StatusCreated {
			t.Fatalf("create rule = %d %s", rec.Code, rec.Body.String())
		}
	}
	var res appReachResource
	h.get("/api/v1/apps/web/reach", http.StatusOK, &res)
	if d := res.Domains[0]; !slices.Equal(d.Allowed, []string{"198.51.100.8"}) || d.OtherAllowed != 2 {
		t.Fatalf("allowed = %v with %d others, want only the rule for this host", d.Allowed, d.OtherAllowed)
	}
}
