package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/glincker/levelrail/internal/tunnelpeer"
)

func TestTunnelVisitorAddress(t *testing.T) {
	t.Setenv("APP_CLOUDFLARED_TRUST_MAX_AGE", "0s")
	t.Setenv(envTrustedProxies, "")
	SetResolvedTrustedProxies(nil)
	connector := netip.MustParseAddr("172.17.0.5")
	lookup := func(context.Context) ([]netip.Addr, error) { return []netip.Addr{connector}, nil }
	t.Cleanup(tunnelpeer.Disable)

	resolve := func(peer string) (string, string) {
		var limited, policy string
		h := IngressHopMiddleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			limited, policy = clientIP(r), policyClientAddr(r).String()
		}))
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = peer + ":4000"
		r.Header.Set(tunnelpeer.Header, "203.0.113.9")
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		h.ServeHTTP(httptest.NewRecorder(), r)
		return limited, policy
	}
	want := func(name, peer, ip string) {
		t.Helper()
		if a, b := resolve(peer); a != ip || b != ip {
			t.Errorf("%s: clientIP=%s policy=%s, want %s", name, a, b, ip)
		}
	}

	tunnelpeer.Disable()
	want("tunnel off", "172.17.0.5", "172.17.0.5")
	tunnelpeer.Enable(tunnelpeer.Source{Subnet: netip.MustParsePrefix("172.17.0.0/16"), Lookup: lookup})
	want("connector", "172.17.0.5", "203.0.113.9")
	want("other container", "172.17.0.6", "172.17.0.6")
	connector = netip.MustParseAddr("172.17.0.7")
	want("new address", "172.17.0.7", "203.0.113.9")
	want("old address", "172.17.0.5", "172.17.0.5")
	connector = netip.MustParseAddr("172.18.0.7")
	want("outside the connector subnet", "172.18.0.7", "172.18.0.7")
}
