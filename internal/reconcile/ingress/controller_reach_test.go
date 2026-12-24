package ingress

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"testing"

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
	got := c.applyReach(context.Background(), claimed, []string{"direct.example.com"})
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
	got := c.applyReach(context.Background(), claimed, nil)
	slices.Sort(got)
	if !slices.Equal(got, []string{"box.tail1234.ts.net", "tail.example.net"}) {
		t.Fatalf("internal hosts = %v", got)
	}
	if !slices.Contains(fake.saved, "tail.example.net=tailnet") {
		t.Fatalf("saved = %v", fake.saved)
	}
}
