package ingress

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/domainreach"
	ingresscfg "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

type reachFake struct {
	ServiceStore
	saved []string
}

func (f *reachFake) ListDomainReach(context.Context) ([]store.DomainReach, error) {
	return []store.DomainReach{
		{Domain: "direct.example.com", Override: "direct"},
		{Domain: "set.example.com", Override: "tunnel"},
	}, nil
}

func (f *reachFake) SaveDetectedReach(_ context.Context, domain, mode, _ string) error {
	f.saved = append(f.saved, domain+"="+mode)
	return nil
}

func TestApplyReachKeepsTunnelHostsOffPublicCA(t *testing.T) {
	t.Parallel()
	fake := &reachFake{}
	c := &Controller{store: fake, logger: slog.Default(), tunnelRoutes: func(context.Context) []string {
		return []string{"routed.example.com", "direct.example.com"}
	}}
	claimed := map[string]string{"routed.example.com": "a", "set.example.com": "b", "direct.example.com": "c", "plain.example.com": "d"}
	got := c.applyReach(context.Background(), claimed, []string{"direct.example.com"}, nil)
	slices.Sort(got)
	if !slices.Equal(got, []string{"routed.example.com", "set.example.com"}) {
		t.Fatalf("internal hosts = %v", got)
	}
	if !slices.Contains(fake.saved, "routed.example.com=tunnel") || slices.Contains(fake.saved, "plain.example.com=tunnel") {
		t.Fatalf("saved = %v", fake.saved)
	}
}

func TestHoldMissingNames(t *testing.T) {
	failures := ingresscfg.DefaultACMEFailures()
	for _, h := range []string{"gone.example.com", "back.example.com"} {
		failures.Record(ingresscfg.ACMEFailure{Identifier: h, Error: "DNS problem: NXDOMAIN looking up A for " + h})
		t.Cleanup(func() { failures.Clear(h) })
	}
	old := lookupHost
	lookupHost = func(_ context.Context, host string) ([]string, error) {
		if host == "back.example.com" {
			return []string{"192.0.2.1"}, nil
		}
		return nil, &net.DNSError{IsNotFound: true}
	}
	t.Cleanup(func() { lookupHost = old })

	c := &Controller{logger: slog.New(slog.DiscardHandler)}
	got := c.holdMissingNames(t.Context(), map[string]string{"gone.example.com": "a", "back.example.com": "a", "fine.example.com": "a"}, nil)
	if !slices.Equal(got, []string{"gone.example.com"}) {
		t.Fatalf("held = %v", got)
	}
}

func TestApplyReachKeepsTailnetHostsOffPublicCA(t *testing.T) {
	old := lookupHost
	lookupHost = func(_ context.Context, host string) ([]string, error) {
		if host == "tail.example.net" {
			return []string{"100.101.102.103"}, nil
		}
		return []string{"192.0.2.1"}, nil
	}
	t.Cleanup(func() { lookupHost = old })
	fake := &reachFake{}
	c := &Controller{store: fake, logger: slog.Default()}
	claimed := map[string]string{"box.tail1234.ts.net": "a", "tail.example.net": "b", "public.example.net": "c"}
	got := c.applyReach(context.Background(), claimed, nil, nil)
	slices.Sort(got)
	if !slices.Equal(got, []string{"box.tail1234.ts.net", "tail.example.net"}) {
		t.Fatalf("internal hosts = %v", got)
	}
	if !slices.Contains(fake.saved, "tail.example.net=tailnet") {
		t.Fatalf("saved = %v", fake.saved)
	}
}

type dns01ReachFake struct {
	ServiceStore
	rows  []store.DomainReach
	saved []string
}

func (f *dns01ReachFake) ListDomainReach(context.Context) ([]store.DomainReach, error) {
	return f.rows, nil
}

func (f *dns01ReachFake) SaveDetectedReach(_ context.Context, domain, mode, reason string) error {
	f.saved = append(f.saved, domain+"="+mode+" "+reason)
	return nil
}

func TestApplyReachAutoDNS01(t *testing.T) {
	old := lookupHost
	lookupHost = func(context.Context, string) ([]string, error) { return []string{"192.0.2.1"}, nil }
	t.Cleanup(func() { lookupHost = old })
	const host = "auto.glincker.com"
	failures := ingresscfg.DefaultACMEFailures()
	t.Cleanup(func() { failures.Clear(host) })
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	detected := store.DomainReach{Domain: host, Detected: "dns01", Reason: domainreach.ReasonBehindNAT, DetectedAt: at}
	failed := store.DomainReach{Domain: host, Detected: "direct", Reason: domainreach.ReasonDNS01Failed, DetectedAt: at}
	picked, reverted := host+"=dns01 "+domainreach.ReasonBehindNAT, host+"=direct "+domainreach.ReasonDNS01Failed
	cases := []struct {
		name     string
		public   bool
		zone     domainreach.Zone
		row      store.DomainReach
		failure  string
		failedAt time.Time
		acmeOff  bool
		upstream bool
		own      []string
		suffixes []string
		want     string
	}{
		{name: "nat and managed zone", zone: domainreach.ZoneManaged, want: picked},
		{name: "public address", public: true, zone: domainreach.ZoneManaged},
		{name: "zone not managed", zone: domainreach.ZoneNotManaged},
		{name: "zone not active", zone: domainreach.ZoneInactive},
		{name: "acme off", zone: domainreach.ZoneManaged, acmeOff: true},
		{name: "tls upstream", zone: domainreach.ZoneManaged, upstream: true},
		{name: "own wildcard certificate", zone: domainreach.ZoneManaged, own: []string{"*.glincker.com"}},
		{name: "internal suffix", zone: domainreach.ZoneManaged, suffixes: []string{"glincker.com"}},
		{name: "dns01 order failed", zone: domainreach.ZoneManaged, row: detected, failure: "no TXT record", failedAt: at.Add(time.Minute), want: reverted},
		{name: "failure before detection", zone: domainreach.ZoneManaged, row: detected, failure: "no TXT record", failedAt: at.Add(300 * time.Millisecond)},
		{name: "late http-01 failure", zone: domainreach.ZoneManaged, row: detected, failure: "Timeout during connect", failedAt: at.Add(time.Minute)},
		{name: "failed dns01 is not picked again", zone: domainreach.ZoneManaged, row: failed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			failures.Clear(host)
			if tc.failure != "" {
				failures.Record(ingresscfg.ACMEFailure{Identifier: host, Error: tc.failure, At: tc.failedAt})
			}
			fake := &dns01ReachFake{}
			if tc.row.Domain != "" {
				fake.rows = []store.DomainReach{tc.row}
			}
			c := &Controller{store: fake, logger: slog.New(slog.DiscardHandler)}
			WithInternalSuffixes(func(context.Context) []string { return tc.suffixes })(c)
			WithAutoDNS01(func(context.Context) bool { return !tc.public },
				func(context.Context, string, string) domainreach.Zone { return tc.zone })(c)
			auto := c.newAutoDNS01(t.Context(), store.IngressSettings{ACMEEnabled: !tc.acmeOff, TLSTerminatedUpstream: tc.upstream},
				ingresscfg.CloudflareDNSProvider{Name: "cloudflare"}, tc.own)
			c.applyReach(t.Context(), map[string]string{host: "a"}, nil, auto)
			if got := strings.Join(fake.saved, ","); got != tc.want {
				t.Errorf("saved = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOrderableDNS01ChecksDetectedHosts(t *testing.T) {
	t.Parallel()
	fake := &dns01ReachFake{rows: []store.DomainReach{
		{Domain: "chosen.example.com", Override: "dns01"},
		{Domain: "gone.example.com", Detected: "dns01"},
		{Domain: "kept.example.com", Detected: "dns01"},
		{Domain: "unknown.example.com", Detected: "dns01"},
	}}
	zones := map[string]domainreach.Zone{
		"chosen.example.com": domainreach.ZoneNotManaged, "gone.example.com": domainreach.ZoneNotManaged,
		"kept.example.com": domainreach.ZoneManaged,
	}
	c := &Controller{store: fake, logger: slog.New(slog.DiscardHandler)}
	WithAutoDNS01(nil, func(_ context.Context, _, host string) domainreach.Zone { return zones[host] })(c)
	got := c.orderableDNS01(t.Context(), []string{"chosen.example.com", "gone.example.com", "kept.example.com", "unknown.example.com"},
		&autoDNS01{c: c, provider: "cloudflare"})
	if !slices.Equal(got, []string{"chosen.example.com", "kept.example.com", "unknown.example.com"}) {
		t.Fatalf("hosts = %v", got)
	}
}

func TestPickDNSProviderByZone(t *testing.T) {
	const host = "app.zone-pick.dev"
	managed, not, unknown := domainreach.ZoneManaged, domainreach.ZoneNotManaged, domainreach.ZoneUnknown
	cfNS, awsNS := []string{"ada.ns.cloudflare.com."}, []string{"ns-1.awsdns-01.org."}
	for _, tc := range []struct {
		name    string
		cf, r53 domainreach.Zone
		ns      []string
		want    string
		asked   bool
	}{
		{name: "only the first holds it", cf: managed, r53: not, want: "cloudflare"},
		{name: "first holds it, second lookup failed", cf: managed, r53: unknown, want: "cloudflare"},
		{name: "only the second holds it", cf: not, r53: managed, ns: awsNS, want: "route53", asked: true},
		{name: "second holds it, no public answer", cf: not, r53: managed, want: "route53", asked: true},
		{name: "first is inactive", cf: domainreach.ZoneInactive, r53: managed, want: "route53", asked: true},
		{name: "both hold it, public DNS decides", cf: managed, r53: managed, ns: awsNS, want: "route53", asked: true},
		{name: "both hold it, no public answer", cf: managed, r53: managed, want: "cloudflare", asked: true},
		{name: "stale copy at the second", cf: not, r53: managed, ns: cfNS, want: "cloudflare", asked: true},
		{name: "first lookup failed", cf: unknown, r53: managed, want: "cloudflare", asked: true},
		{name: "every lookup failed, public DNS decides", cf: unknown, r53: unknown, ns: awsNS, want: "route53", asked: true},
		{name: "nobody holds it", cf: not, r53: not, want: "cloudflare"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := stubNameServers(t, host, func() ([]string, error) {
				if tc.ns == nil {
					return nil, errors.New("timeout")
				}
				return tc.ns, nil
			})
			c := &Controller{}
			WithAutoDNS01(nil, func(_ context.Context, provider, _ string) domainreach.Zone {
				return map[string]domainreach.Zone{"cloudflare": tc.cf, "route53": tc.r53}[provider]
			})(c)
			_, pick := c.dnsProviderPicker(t.Context(), []ingresscfg.DNS01Provider{
				ingresscfg.CloudflareDNSProvider{Name: "cloudflare"}, ingresscfg.Route53DNSProvider{Name: "route53"},
			})
			if got := dns01ProviderName(pick("*." + host)); got != tc.want {
				t.Errorf("provider = %q, want %q", got, tc.want)
			}
			if (*asked > 0) != tc.asked {
				t.Errorf("name server lookups = %d, want any: %v", *asked, tc.asked)
			}
		})
	}
}

// stubNameServers replaces public name server lookups and counts them.
func stubNameServers(t *testing.T, host string, answer func() ([]string, error)) *int {
	t.Helper()
	old, asked := lookupNameServers, 0
	lookupNameServers = func(context.Context, string) ([]string, error) {
		asked++
		return answer()
	}
	delegations.Delete(host)
	t.Cleanup(func() {
		lookupNameServers = old
		delegations.Delete(host)
	})
	return &asked
}

func TestDelegationKeepsLastAnswerOnFailure(t *testing.T) {
	const host = "sticky.zone-pick.dev"
	stubNameServers(t, host, func() ([]string, error) { return nil, errors.New("timeout") })
	delegations.Store(host, delegation{provider: "route53", at: time.Now().Add(-24 * time.Hour)})
	if got := delegatedProvider(t.Context(), host, (&Controller{}).delegationLimitsNow(t.Context())); got != "route53" {
		t.Fatalf("provider = %q, want the last answer", got)
	}
}
