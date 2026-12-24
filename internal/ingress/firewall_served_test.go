package ingress

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/edgefw"
)

func TestFirewallModule_RecordsClassErrorsAndOwnCacheOnly(t *testing.T) {
	m := firewallFixture(t, nil, edgefw.DefaultSettings())
	stats := edgefw.Default().Stats
	stats.SetOwners(map[string]edgefw.Owner{"served.test": {Kind: edgefw.OwnerApp, Name: "served"}})
	t.Cleanup(func() { stats.SetOwners(nil) })
	do := func(accept string, h caddyhttp.HandlerFunc) {
		req := httptest.NewRequest(http.MethodGet, "http://served.test/x", nil)
		req.Header.Set("Accept", accept)
		req.Header.Set("User-Agent", "Mozilla/5.0")
		req = req.WithContext(context.WithValue(req.Context(), caddyhttp.VarsCtxKey, map[string]any{}))
		_ = m.ServeHTTP(httptest.NewRecorder(), req, h)
	}
	do("text/html", func(w http.ResponseWriter, r *http.Request) error {
		r.Header.Del("Accept")
		w.Header().Set("Content-Type", "text/html")
		markCacheOutcome(r, edgefw.CacheHit)
		_, _ = w.Write([]byte("ok"))
		return nil
	})
	do("application/json", func(w http.ResponseWriter, _ *http.Request) error {
		w.Header().Set(CacheStatusHeader, cacheHit)
		return caddyhttp.Error(http.StatusBadGateway, context.DeadlineExceeded)
	})
	now := time.Now()
	d := stats.View(edgefw.Filter{App: "served"}).Detail(now.Add(-time.Hour), now)
	if c := d.ClassCounts(); c["page"] != 1 || c["api"] != 1 {
		t.Fatalf("classes = %v", c)
	}
	if d.Cached != 1 || d.ServerErrors != 1 {
		t.Fatalf("an app's own X-Cache must not count, detail = %+v", d)
	}
}
