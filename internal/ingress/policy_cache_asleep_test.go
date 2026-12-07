package ingress

import (
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestCacheAsleepServesOnlyFreshOrStaleIfError(t *testing.T) {
	rule := allPaths
	rule.StaleIfErrorSeconds = 300
	cookieRule := allPaths
	cookieRule.CacheWithCookies = true
	tests := []struct {
		name   string
		rule   trafficpolicy.CacheRule
		method string
		hdr    map[string]string
		age    time.Duration
		want   string
		wakes  bool
	}{
		{"fresh page", rule, http.MethodGet, nil, 10 * time.Second, "HIT", false},
		{"inside stale if error", rule, http.MethodGet, nil, 3 * time.Minute, "STALE", false},
		{"past every window", rule, http.MethodGet, nil, time.Hour, "", true},
		{"post", rule, http.MethodPost, nil, 0, "", true},
		{"cookie", rule, http.MethodGet, map[string]string{"Cookie": "s=1"}, 0, "", true},
		{"authorization", rule, http.MethodGet, map[string]string{"Authorization": "Bearer x"}, 0, "", true},
		{"client revalidates", rule, http.MethodGet, map[string]string{"Cache-Control": "no-cache"}, 0, "", true},
		{"cookie rule", cookieRule, http.MethodGet, nil, 0, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newCacheHarness(tc.rule)
			h.do(t, http.MethodGet, "a.example.com", "/page", nil)
			h.m.AsleepOnly = true
			h.now = h.now.Add(tc.age)
			before := h.calls.Load()
			rec := h.do(t, tc.method, "a.example.com", "/page", tc.hdr)
			if woke := h.calls.Load() != before; woke != tc.wakes {
				t.Fatalf("woke = %v, want %v", woke, tc.wakes)
			}
			if !tc.wakes && rec.Header().Get(CacheStatusHeader) != tc.want {
				t.Fatalf("outcome = %q, want %q", rec.Header().Get(CacheStatusHeader), tc.want)
			}
		})
	}
}

func TestCacheAsleepMissNeverStores(t *testing.T) {
	h := newCacheHarness(allPaths)
	h.m.AsleepOnly = true
	h.do(t, http.MethodGet, "a.example.com", "/cold", nil)
	h.do(t, http.MethodGet, "a.example.com", "/cold", nil)
	if got := h.calls.Load(); got != 2 {
		t.Fatalf("upstream calls = %d, a waking response must not be cached", got)
	}
}

func TestCacheRefusesCookieEntriesAfterRuleTurnsOff(t *testing.T) {
	on := allPaths
	on.CacheWithCookies = true
	on.StaleIfErrorSeconds = 300
	for _, asleep := range []bool{false, true} {
		h := newCacheHarness(on)
		h.do(t, http.MethodGet, "a.example.com", "/page", map[string]string{"Cookie": "s=1"})
		h.m.Rules = []trafficpolicy.CacheRule{allPaths}
		h.m.AsleepOnly = asleep
		before := h.calls.Load()
		h.do(t, http.MethodGet, "a.example.com", "/page", nil)
		if h.calls.Load() == before {
			t.Fatalf("asleep=%v: a page stored with cookies was served after the rule changed", asleep)
		}
	}
}
