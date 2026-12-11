package privateaccess

import (
	"net/netip"
	"testing"

	"github.com/glincker/levelrail/internal/modedetect"
	"github.com/glincker/levelrail/internal/spec"
)

func addrs(s ...string) []netip.Addr {
	var out []netip.Addr
	for _, v := range s {
		out = append(out, netip.MustParseAddr(v))
	}
	return out
}

func TestDetectFindsTailnetAndWireGuard(t *testing.T) {
	links := Detect([]modedetect.Interface{
		{Name: "eth0", Addrs: addrs("203.0.113.5")},
		{Name: "tailscale0", Addrs: addrs("fe80::1", "fd7a:115c:a1e0::5", "100.101.2.3")},
		{Name: "wg-home", Addrs: addrs("10.8.0.2")},
		{Name: "wg0", Addrs: addrs("fe80::2")},
	})
	if len(links) != 2 || links[0].Name != "tailscale0" || links[0].Kind != KindTailscale || links[1].Kind != KindWireGuard {
		t.Fatalf("links: %+v", links)
	}
	if links[0].Address() != "100.101.2.3" {
		t.Fatalf("ipv4 first: %v", links[0].Addresses)
	}
	if got := Detect([]modedetect.Interface{{Name: "eth0", Addrs: addrs("10.0.0.4")}}); len(got) != 0 {
		t.Fatalf("no private link must detect nothing: %+v", got)
	}
}

func TestPickNeedsAPinForSeveralLinks(t *testing.T) {
	two := []Link{{Name: "a", Addresses: []string{"1.1.1.1"}}, {Name: "b"}}
	if _, ok := Pick(two, ""); ok {
		t.Fatal("two links without a pin must not pick")
	}
	if l, ok := Pick(two, "b"); !ok || l.Name != "b" {
		t.Fatalf("pin: %+v %v", l, ok)
	}
	if _, ok := Pick(nil, ""); ok {
		t.Fatal("no links must not pick")
	}
}

func TestRebindKeepsRoutesAndShrinksPublic(t *testing.T) {
	app := App{Name: "web", BindAddress: "public", HostPort: 8080, Domains: []string{"a.example.com"},
		Ports: []spec.PublishedPort{{HostPort: 9000, Bind: spec.PortBindPublic}, {HostPort: 9001, Bind: spec.PortBindPrivate}}}
	if ok, why := Eligible(app, "100.64.0.9"); !ok {
		t.Fatalf("eligible: %s", why)
	}
	before := Exposures([]App{app})
	after := Exposures([]App{Rebind(app, "100.64.0.9")})
	d := Compare(before, after)
	if !d.Unchanged() || len(d.Removed) != 2 {
		t.Fatalf("diff: %+v", d)
	}
	if Fingerprint(before) == Fingerprint(after) {
		t.Fatal("fingerprint must change when public ports drop")
	}
	if got := Public(after); len(got) != 1 || got[0].Kind != ExposureRoute {
		t.Fatalf("route stays public: %+v", got)
	}
}

func TestEligibleFailsClosed(t *testing.T) {
	cases := map[string]App{
		"remote_node": {HostPort: 1, BindAddress: "public", Remote: true},
		"not_direct":  {BindAddress: "public"},
		"not_public":  {HostPort: 1, BindAddress: "private"},
	}
	for why, a := range cases {
		if ok, got := Eligible(a, "100.64.0.9"); ok || got != why {
			t.Fatalf("%s: %v %s", why, ok, got)
		}
	}
	if ok, why := Eligible(App{HostPort: 1, BindAddress: "public"}, ""); ok || why != "no_address" {
		t.Fatalf("no address: %v %s", ok, why)
	}
}

func TestAppAndDashboardURLs(t *testing.T) {
	apps := []App{{Name: "a", BindAddress: "public", HostPort: 8080}, {Name: "b", BindAddress: "private", HostPort: 8081}, {Name: "c", BindAddress: "100.64.0.9", HostPort: 8082}}
	got := AppURLs(apps, "100.64.0.9")
	if len(got) != 2 || got[0].URL != "http://100.64.0.9:8080" || got[1].App != "c" {
		t.Fatalf("urls: %+v", got)
	}
	if u, ok := DashboardURL("0.0.0.0:8080", "100.64.0.9"); !ok || u != "http://100.64.0.9:8080" {
		t.Fatalf("dashboard: %s %v", u, ok)
	}
	if _, ok := DashboardURL("127.0.0.1:8080", "100.64.0.9"); ok {
		t.Fatal("loopback listener is not reachable on the private address")
	}
}

func TestDetectRejectsPublicWireGuardAndCarrierNAT(t *testing.T) {
	links := Detect([]modedetect.Interface{
		{Name: "wg0", Addrs: addrs("203.0.113.9")},
		{Name: "wg1", Addrs: addrs("203.0.113.9", "10.9.0.2")},
		{Name: "wwan0", Addrs: addrs("100.70.1.1")},
		{Name: "ens3", Addrs: addrs("100.100.5.5")},
		{Name: "utun4", Addrs: addrs("100.101.2.3")},
	})
	if len(links) != 2 || links[0].Name != "utun4" || links[0].Kind != KindTailscale || links[1].Name != "wg1" {
		t.Fatalf("links: %+v", links)
	}
	if len(links[1].Addresses) != 1 || links[1].Addresses[0] != "10.9.0.2" {
		t.Fatalf("public wg address kept: %+v", links[1])
	}
}

func TestCompareSeesARebindToAnotherPublicAddress(t *testing.T) {
	app := App{Name: "web", BindAddress: "public", HostPort: 8080}
	moved := Exposures([]App{Rebind(app, "203.0.113.9")})
	d := Compare(Exposures([]App{app}), moved)
	if d.Unchanged() || len(d.Added) != 1 {
		t.Fatalf("rebind to a public address must show as added: %+v", d)
	}
}
