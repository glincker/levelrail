package edgefw

import (
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficclass"
)

func ownedStats(t *testing.T, limit int) *Stats {
	t.Helper()
	l := DefaultLimits()
	l.MaxStatScopes = limit
	s := NewStats(l)
	s.SetOwners(map[string]Owner{
		"shop.example.com":  {Kind: OwnerApp, Name: "shop"},
		"www.example.com":   {Kind: OwnerApp, Name: "shop"},
		"*.pre.example.com": {Kind: OwnerApp, Name: "blog"},
		"Panel.example.com": {Kind: OwnerPlatform, Name: PlatformDashboard},
	})
	return s
}

func hit(s *Stats, host string, n int) {
	for i := 0; i < n; i++ {
		s.Observe(Observation{At: t0, Outcome: OutcomeAllowed, Host: host, Path: "/" + host, Served: Served{Class: trafficclass.Page, Status: 200}})
	}
}

func total(v View) uint64 {
	var n uint64
	for _, c := range v.Totals(t0.Add(-time.Hour), t0) {
		n += c
	}
	return n
}

func TestViewAttribution(t *testing.T) {
	s := ownedStats(t, 8)
	hit(s, "shop.example.com", 1)
	hit(s, "www.example.com", 2)
	hit(s, "x.pre.example.com", 4)
	hit(s, "panel.example.com", 8)
	hit(s, "203.0.113.7", 16)
	hit(s, "scanner.test", 32)
	onlyShop := func(app string) bool { return app == "shop" }
	tests := []struct {
		name string
		f    Filter
		want uint64
	}{
		{"everything", Filter{}, 63},
		{"apps leave the dashboard out", Filter{Source: SourceApps}, 7},
		{"dashboard alone", Filter{Source: SourcePlatform}, 8},
		{"unclaimed", Filter{Source: SourceOther}, 48},
		{"one app sums its domains", Filter{App: "shop"}, 3},
		{"one domain", Filter{Host: "WWW.example.com"}, 2},
		{"wildcard domain", Filter{App: "blog"}, 4},
		{"limited caller", Filter{Allow: onlyShop}, 3},
		{"limited caller asks for another app", Filter{App: "blog", Allow: onlyShop}, 0},
		{"limited caller asks for the dashboard", Filter{Source: SourcePlatform, Allow: onlyShop}, 0},
		{"limited caller asks for the dashboard host", Filter{Host: "panel.example.com", Allow: onlyShop}, 0},
		{"limited caller asks for unknown hosts", Filter{Source: SourceOther, Allow: onlyShop}, 0},
	}
	for _, tt := range tests {
		if got := total(s.View(tt.f)); got != tt.want {
			t.Errorf("%s = %d, want %d", tt.name, got, tt.want)
		}
	}
	for _, row := range s.View(Filter{Allow: onlyShop}).Top(DimPath, t0, 50) {
		if row.Key != "/shop.example.com" && row.Key != "/www.example.com" {
			t.Errorf("limited caller sees path %q", row.Key)
		}
	}
}

func TestMadeUpHostsNeverTakeARealHostsPlace(t *testing.T) {
	s := ownedStats(t, 4)
	for i := 0; i < 500; i++ {
		hit(s, "h"+strconv.Itoa(i)+".test", 1)
	}
	hit(s, "shop.example.com", 5)
	if got := total(s.View(Filter{App: "shop"})); got != 5 {
		t.Fatalf("shop = %d, want 5", got)
	}
	if len(s.hosts) != 1 || len(s.shared) != 1 {
		t.Fatalf("scopes = %d hosts, %d shared", len(s.hosts), len(s.shared))
	}
}

func TestHostCapOverflowsAndFollowsTheLiveLimit(t *testing.T) {
	s := ownedStats(t, 1)
	hit(s, "shop.example.com", 1)
	hit(s, "www.example.com", 2)
	if got := total(s.View(Filter{Source: SourceApps})); got != 3 {
		t.Fatalf("apps total = %d, want 3 with the overflow", got)
	}
	if got := total(s.View(Filter{Allow: func(string) bool { return true }})); got != 1 {
		t.Fatalf("limited caller saw the shared overflow: %d", got)
	}
	s.SetMaxHosts(func() int { return 5 })
	s.Observe(Observation{At: t0.Add(2 * time.Minute), Outcome: OutcomeAllowed, Host: "www.example.com"})
	if s.hosts["www.example.com"] == nil {
		t.Fatal("raised cap not applied")
	}
}

func TestSetOwnersDropsCountersOfAMovedHost(t *testing.T) {
	s := ownedStats(t, 8)
	hit(s, "shop.example.com", 3)
	hit(s, "www.example.com", 2)
	s.SetOwners(map[string]Owner{"shop.example.com": {Kind: OwnerApp, Name: "other"}, "www.example.com": {Kind: OwnerApp, Name: "shop"}})
	if got := total(s.View(Filter{App: "other"})); got != 0 {
		t.Fatalf("new owner sees %d old requests", got)
	}
	if got := total(s.View(Filter{App: "shop"})); got != 2 {
		t.Fatalf("kept host lost its counters: %d", got)
	}
}

func TestDetailSplitsClassesErrorsAndCache(t *testing.T) {
	s := ownedStats(t, 8)
	add := func(o Outcome, sv Served) {
		s.Observe(Observation{At: t0, Outcome: o, Host: "shop.example.com", Served: sv})
	}
	add(OutcomeAllowed, Served{Class: trafficclass.Page, Status: 200, Cache: CacheHit})
	add(OutcomeAllowed, Served{Class: trafficclass.API, Status: 502, Cache: CacheMiss})
	add(OutcomeAllowed, Served{Class: trafficclass.Monitor, Status: 404})
	add(OutcomeDenied, Served{Class: trafficclass.Bot, Status: 403})
	d := s.View(Filter{App: "shop"}).Detail(t0.Add(-time.Hour), t0)
	c := d.ClassCounts()
	if c["page"] != 1 || c["api"] != 1 || c["monitor"] != 1 || d.Bots() != 1 {
		t.Fatalf("classes = %v", c)
	}
	if d.ServerErrors != 1 || d.ClientErrors != 1 || d.Cached != 1 || d.Missed != 1 {
		t.Fatalf("detail = %+v", d)
	}
	if old := s.View(Filter{App: "shop"}).Detail(t0.Add(23*time.Hour), t0.Add(25*time.Hour)); old.Cached != 0 {
		t.Fatalf("expired buckets counted: %+v", old)
	}
}
