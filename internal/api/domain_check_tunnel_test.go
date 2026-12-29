package api

import (
	"context"
	"testing"
)

func TestDomainCheckTunnelNameAtCloudflareIsConnected(t *testing.T) {
	for addr, want := range map[string]string{"104.21.7.124": domainCheckStatusConnected, "203.0.113.50": domainCheckStatusResolvesElsewhere} {
		rt, db := newTestRouterWithLookupHost(t, "198.51.100.7", func(context.Context, string) ([]string, error) {
			return []string{addr}, nil
		})
		rt.proxyIntegration = &proxyIntegrationDeps{store: db}
		rt.publicLookup = func(context.Context, string) []resolverResult { return nil }
		if err := db.SetDomainReachOverride(context.Background(), "p.example.com", "tunnel"); err != nil {
			t.Fatal(err)
		}
		if got := rt.runDomainCheckAgainst(context.Background(), "p.example.com", "198.51.100.7", false, true, nil); got.Status != want {
			t.Errorf("%s: status %s, want %s", addr, got.Status, want)
		}
	}
}
