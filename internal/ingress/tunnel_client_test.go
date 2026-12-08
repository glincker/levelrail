package ingress

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"

	"github.com/glincker/levelrail/internal/tunnelpeer"
)

func TestTunnelClientRewrite(t *testing.T) {
	tunnelpeer.Enable(tunnelpeer.Source{Subnet: netip.MustParsePrefix("172.17.0.0/16"), Lookup: func(context.Context) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("172.17.0.5")}, nil
	}})
	t.Cleanup(tunnelpeer.Disable)

	for _, tc := range []struct{ name, peer, header, client, kept string }{
		{"connector", "172.17.0.5", "203.0.113.9", "203.0.113.9", "203.0.113.9"},
		{"spoof from another container", "172.17.0.6", "203.0.113.9", "172.17.0.6", ""},
		{"loopback claim", "172.17.0.5", "127.0.0.1", "172.17.0.5", ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.peer + ":4000"
		r.Header.Set(tunnelpeer.Header, tc.header)
		r = r.WithContext(context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{
			caddyhttp.ClientIPVarKey: tc.peer, caddyhttp.TrustedProxyVarKey: false,
		}))
		applyTunnelClient(r)
		if got := requestClientAddr(r).String(); got != tc.client {
			t.Errorf("%s: client=%s, want %s", tc.name, got, tc.client)
		}
		if r.RemoteAddr != tc.client+":4000" {
			t.Errorf("%s: RemoteAddr=%s", tc.name, r.RemoteAddr)
		}
		if got := r.Header.Get(tunnelpeer.Header); got != tc.kept {
			t.Errorf("%s: header=%q, want %q", tc.name, got, tc.kept)
		}
	}
}
