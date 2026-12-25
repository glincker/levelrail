package edgefw

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func testEngine() *Engine { return New(DefaultLimits(), trafficpolicy.DefaultLimits()) }

func denyPath(id, scope, prefix string) Rule {
	return Rule{ID: id, Name: id, Scope: scope, Enabled: true, Action: ActionDeny, Conditions: []Condition{{Field: FieldPath, Op: OpStartsWith, Value: prefix}}}
}

func get(host, path, ip string) *Request {
	return &Request{Method: "GET", Host: host, Path: path, IP: netip.MustParseAddr(ip)}
}

func TestDryRunCountsWithoutStopping(t *testing.T) {
	now := time.Now()
	for _, action := range []Action{ActionDeny, ActionChallenge, ActionRateLimit} {
		e := testEngine()
		r := denyPath("r", "", "/x")
		r.Action, r.DryRun = action, true
		if action == ActionRateLimit {
			r.RateCount, r.RateWindowSeconds = 1, 60
		}
		e.SetRules([]Rule{r})
		e.Evaluate(get("a.test", "/x", "203.0.113.1"), now)
		v := e.Evaluate(get("a.test", "/x", "203.0.113.1"), now)
		if v.Action != "" || !v.Logged || e.Stats.RuleHits("r", now).Total != 2 {
			t.Errorf("%s: verdict %+v, hits %d", action, v, e.Stats.RuleHits("r", now).Total)
		}
	}
}

func TestPreviewReplaysRecentRequests(t *testing.T) {
	e := testEngine()
	now := time.Now()
	e.SetAppHosts(map[string][]string{"shop": {"shop.test"}})
	e.Finished(get("shop.test", "/x/1", "203.0.113.1"), Verdict{}, 200, now)
	e.Finished(get("shop.test", "/x/1", "203.0.113.2"), Verdict{}, 404, now)
	e.Finished(get("other.test", "/x/1", "203.0.113.3"), Verdict{}, 200, now)
	p := e.Preview(denyPath("r", "app:shop", "/x"))
	if p.Scanned != 3 || p.Matched != 2 || p.MatchedOK != 1 || p.Clients != 2 || len(p.Samples) != 1 || p.Samples[0].Count != 2 {
		t.Fatalf("preview = %+v", p)
	}
	r := denyPath("r", "", "/x")
	r.Conditions = append(r.Conditions, Condition{Field: FieldHeader, Op: OpExists, Name: "x-a"})
	if p := e.Preview(r); p.Matched != 0 || len(p.Unsupported) != 1 {
		t.Fatalf("a header rule must say it cannot be previewed: %+v", p)
	}
}

func TestAppScopeFollowsHosts(t *testing.T) {
	e := testEngine()
	now := time.Now()
	e.SetRules([]Rule{denyPath("r", "app:shop", "/x"), denyPath("h", "a.shop.test", "/h")})
	denied := func(host, path string) bool {
		return e.Evaluate(get(host, path, "203.0.113.1"), now).Action == ActionDeny
	}
	if denied("shop.test", "/x") {
		t.Fatal("matched before the app had a host")
	}
	e.SetAppHosts(map[string][]string{"shop": {"shop.test", "*.shop.test"}, "blog": {"blog.test"}})
	for host, want := range map[string]bool{"shop.test": true, "a.shop.test": true, "b.shop.test": true, "blog.test": false, "unknown.test": false} {
		if denied(host, "/x") != want {
			t.Errorf("%s denied = %v", host, !want)
		}
	}
	if !denied("a.shop.test", "/h") || denied("shop.test", "/h") {
		t.Error("a host rule must stay on its host")
	}
}

func TestExemptRequestsAndAdminGrace(t *testing.T) {
	e := testEngine()
	now := time.Now()
	e.SetDashboardHosts([]string{"panel.test"})
	e.SetRules([]Rule{denyPath("all", "", "/")})
	post := func(host, path string) *Request { r := get(host, path, "203.0.113.1"); r.Method = "POST"; return r }
	tests := []struct {
		name string
		req  *Request
		pass bool
	}{
		{"acme on any host", get("a.test", "/.well-known/acme-challenge/tok_en-1", "203.0.113.1"), true},
		{"acme with a subpath", get("a.test", "/.well-known/acme-challenge/../admin", "203.0.113.1"), false},
		{"dashboard webhook", post("panel.test", "/api/v1/hooks/deploy/a/b"), true},
		{"webhook path on an app host", post("a.test", "/api/v1/hooks/deploy/a/b"), false},
		{"traversal out of the webhook path", post("panel.test", "/api/v1/hooks/../users"), false},
		{"webhook path by GET", get("panel.test", "/api/v1/hooks/deploy/a/b", "203.0.113.1"), false},
		{"look-alike path", post("panel.test", "/api/v1/github-app/webhooks-admin"), false},
		{"stranger on the dashboard", get("panel.test", "/", "203.0.113.1"), false},
	}
	for _, tt := range tests {
		if got := e.Evaluate(tt.req, now).Action != ActionDeny; got != tt.pass {
			t.Errorf("%s: pass = %v", tt.name, got)
		}
	}
	e.GrantAdmin(netip.MustParseAddr("203.0.113.9"), now)
	if e.Evaluate(get("panel.test", "/", "203.0.113.9"), now).Action == ActionDeny {
		t.Error("a signed-in admin lost the dashboard")
	}
	if e.Evaluate(get("a.test", "/", "203.0.113.9"), now).Action != ActionDeny {
		t.Error("the grace must only cover dashboard hosts")
	}
	if e.Evaluate(get("panel.test", "/", "203.0.113.9"), now.Add(e.lim.AdminGrace)).Action != ActionDeny {
		t.Error("the grace must end")
	}
	e.Bans.Add(netip.MustParseAddr("203.0.113.9"), "test", time.Hour, now)
	if e.Evaluate(get("panel.test", "/", "203.0.113.9"), now).Action == ActionDeny {
		t.Error("a ban took the dashboard from a signed-in admin")
	}
	e.SetRules([]Rule{denyIP("ip", "203.0.113.0/24")})
	if e.Evaluate(get("panel.test", "/", "203.0.113.9"), now).Action != ActionDeny {
		t.Error("a deny on the address must win over the grace")
	}
}

func denyIP(id, value string) Rule {
	return Rule{ID: id, Name: id, Enabled: true, Action: ActionDeny, Conditions: []Condition{{Field: FieldIP, Op: OpInCIDR, Value: value}}}
}

func TestCertValidationStillMeetsAddressChecks(t *testing.T) {
	const path = "/.well-known/acme-challenge/token-1"
	now := time.Now()
	e := testEngine()
	s := DefaultSettings()
	until := now.Add(time.Hour)
	s.AttackUntil, s.AttackChallenge = &until, true
	e.SetSettings(s)
	e.SetRules([]Rule{denyPath("all", "", "/"), denyIP("ip", "198.51.100.0/24")})
	// An empty action sends the request on to the attack mode limits; allow would skip them.
	if v := e.Evaluate(get("a.test", path, "203.0.113.1"), now); v.Action != "" {
		t.Errorf("clean address = %+v, want no decision", v)
	}
	if v := e.Evaluate(get("a.test", path, "198.51.100.7"), now); v.RuleID != "ip" || v.Action != ActionDeny {
		t.Errorf("denied address = %+v", v)
	}
	e.Bans.Add(netip.MustParseAddr("203.0.113.2"), "test", time.Hour, now)
	if v := e.Evaluate(get("a.test", path, "203.0.113.2"), now); v.Reason != ReasonBan {
		t.Errorf("banned address = %+v", v)
	}
}

func TestAppScopeCoversRoutedHosts(t *testing.T) {
	e := testEngine()
	now := time.Now()
	e.SetRules([]Rule{denyPath("r", "app:shop", "/x")})
	denied := func(host string) bool {
		return e.Evaluate(get(host, "/x", "203.0.113.1"), now).Action == ActionDeny
	}
	e.SetRoutedHosts(map[string]string{"Shop.auto.test": "shop", "moved.test": "shop"})
	// A refresh from the store must not drop what the ingress serves, nor win over it.
	e.SetAppHosts(map[string][]string{"shop": {"shop.test"}, "blog": {"moved.test"}})
	for _, h := range []string{"shop.auto.test", "shop.test", "moved.test"} {
		if !denied(h) {
			t.Errorf("%s escaped the app rule", h)
		}
	}
	e.SetRoutedHosts(nil)
	if denied("shop.auto.test") || !denied("shop.test") {
		t.Error("a host the ingress dropped must leave the scope, a saved one must stay")
	}
}

type fakeDNS struct {
	ptr map[string]string
	fwd map[string]string
}

func (f fakeDNS) LookupAddr(_ context.Context, a string) ([]string, error) {
	if n, ok := f.ptr[a]; ok {
		return []string{n + "."}, nil
	}
	return nil, errors.New("no name")
}

func (f fakeDNS) LookupNetIP(_ context.Context, _, h string) ([]netip.Addr, error) {
	if a, ok := f.fwd[h]; ok {
		return []netip.Addr{netip.MustParseAddr(a)}, nil
	}
	return nil, errors.New("no address")
}

func TestVerifiedNeedsProofOfAddress(t *testing.T) {
	e := testEngine()
	e.SetResolver(fakeDNS{
		ptr: map[string]string{"203.0.113.1": "crawl-1.googlebot.com", "203.0.113.2": "crawl-1.googlebot.com", "203.0.113.3": "evilgooglebot.com"},
		fwd: map[string]string{"crawl-1.googlebot.com": "203.0.113.1", "evilgooglebot.com": "203.0.113.3"},
	})
	s := DefaultSettings()
	s.VerifiedClients = []VerifiedClient{{Name: "Monitor", UserAgent: "UptimeCheck", Ranges: []string{"198.51.100.0/24"}}}
	e.SetSettings(s)
	now := time.Now()
	tests := []struct {
		name, ip, ua string
		want         bool
	}{
		{"real crawler", "203.0.113.1", "Mozilla/5.0 (compatible; Googlebot/2.1)", true},
		{"name does not resolve back", "203.0.113.2", "Googlebot/2.1", false},
		{"look-alike domain", "203.0.113.3", "Googlebot/2.1", false},
		{"no reverse name", "203.0.113.4", "Googlebot/2.1", false},
		{"crawler address, other agent", "203.0.113.1", "curl/8", false},
		{"monitor in its range", "198.51.100.7", "UptimeCheck/1", true},
		{"monitor agent elsewhere", "203.0.113.5", "UptimeCheck/1", false},
	}
	for _, tt := range tests {
		req := &Request{IP: netip.MustParseAddr(tt.ip), UserAgent: tt.ua}
		e.Verified(req, now)
		waitLookups(t, e)
		if got := e.Verified(req, now); got != tt.want {
			t.Errorf("%s: verified = %v", tt.name, got)
		}
	}
	bad := DefaultSettings()
	bad.VerifiedClients = []VerifiedClient{{Name: "x", UserAgent: "agent"}, {Name: "y", UserAgent: "agent", Ranges: []string{"0.0.0.0/0"}}}
	if err := bad.Validate(DefaultLimits(), time.Hour, now); err == nil || !strings.Contains(err.Error(), "too wide") || !strings.Contains(err.Error(), "proves nothing") {
		t.Errorf("unproven clients must be refused, got %v", err)
	}
}

func waitLookups(t *testing.T, e *Engine) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		e.verify.mu.Lock()
		n := len(e.verify.inflight)
		e.verify.mu.Unlock()
		if n == 0 {
			return
		}
	}
	t.Fatal("lookup did not finish")
}
