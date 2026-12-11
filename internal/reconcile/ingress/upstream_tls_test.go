package ingress

import (
	"context"
	"log/slog"
	"testing"
)

type upstreamStore struct{ ServiceStore }

func (upstreamStore) GetFixitSetting(context.Context, string) (string, bool, error) {
	return "lr.demohost.dev", true, nil
}

func TestUpstreamTLSNeedsALiveTunnelRoute(t *testing.T) {
	t.Parallel()
	var routes []string
	c := &Controller{store: upstreamStore{}, logger: slog.Default()}
	WithTunnelRoutes(func(context.Context) []string { return routes })(c)
	if got := c.upstreamTLSHosts(context.Background(), "lr.demohost.dev"); got != nil {
		t.Fatalf("unrouted host got the internal issuer: %v", got)
	}
	routes = []string{"lr.demohost.dev"}
	if got := c.upstreamTLSHosts(context.Background(), "lr.demohost.dev"); len(got) != 1 {
		t.Fatalf("routed host = %v, want it", got)
	}
}
