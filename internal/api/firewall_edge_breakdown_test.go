package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/trafficclass"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestFirewallEdge_BreakdownAndCallerScope(t *testing.T) {
	rt, tok, cookie := newScopedListFixture(t)
	eng := edgefw.New(edgefw.DefaultLimits(), trafficpolicy.DefaultLimits())
	rt.edgeFW.engine = eng
	eng.Stats.SetOwners(map[string]edgefw.Owner{
		"alpha.example.com": {Kind: edgefw.OwnerApp, Name: "alpha-app"},
		"beta.example.com":  {Kind: edgefw.OwnerApp, Name: "beta-app"},
		"panel.example.com": {Kind: edgefw.OwnerPlatform, Name: edgefw.PlatformDashboard},
	})
	for _, host := range []string{"alpha.example.com", "beta.example.com", "panel.example.com", "scan.test"} {
		eng.Stats.Observe(edgefw.Observation{At: time.Now(), Outcome: edgefw.OutcomeAllowed, Host: host, Path: "/at-" + strings.Split(host, ".")[0],
			IP: mustAddr("198.51.100.4"), Served: edgefw.Served{Class: trafficclass.Page, Status: 200, Cache: edgefw.CacheHit}})
	}
	full := func(path string) string {
		rec := fwCall(t, rt, cookie, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	limited := func(path string) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, fwBase+path, nil)
		bearer(tok)(req)
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("limited %s = %d %s", path, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}

	var b firewallBreakdownResource
	if err := json.Unmarshal([]byte(full("/breakdown")), &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Apps) != 2 || b.Totals.Requests != 2 || b.Platform == nil || b.Platform.Requests != 1 || b.Unknown == nil || !b.DashboardOnEdge {
		t.Fatalf("breakdown = %+v", b)
	}
	if a := b.Apps[0]; a.App != "alpha-app" || len(a.Domains) != 1 || a.Cached != 1 || a.Origin != 0 || a.CacheHitRate != 1 || a.Classes["page"] != 1 {
		t.Fatalf("alpha = %+v", a)
	}

	body := limited("/breakdown")
	for _, leak := range []string{"beta", "panel", "platform", "scan"} {
		if strings.Contains(body, leak) {
			t.Errorf("limited breakdown leaks %q: %s", leak, body)
		}
	}
	for _, tt := range []struct {
		query string
		want  uint64
	}{
		{"", 1}, {"?app=alpha-app", 1}, {"?app=beta-app", 0}, {"?scope=beta.example.com", 0},
		{"?scope=panel.example.com", 0}, {"?source=platform", 0}, {"?source=other", 0},
	} {
		var st firewallStatusResource
		if err := json.Unmarshal([]byte(limited("/status"+tt.query)), &st); err != nil || st.Totals["allowed"] != tt.want || st.Classes["page"] != tt.want {
			t.Errorf("limited status %q = %+v, %v; want %d", tt.query, st.Totals, err, tt.want)
		}
		var pts []firewallSeriesPoint
		if err := json.Unmarshal([]byte(limited("/series"+tt.query)), &pts); err != nil {
			t.Fatal(err)
		}
		var n uint64
		for _, p := range pts {
			n += p.Counts["allowed"]
		}
		if n != tt.want {
			t.Errorf("limited series %q = %d, want %d", tt.query, n, tt.want)
		}
	}
	if rec := fwCall(t, rt, cookie, http.MethodGet, "/status?source=nope", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad source = %d", rec.Code)
	}
}
