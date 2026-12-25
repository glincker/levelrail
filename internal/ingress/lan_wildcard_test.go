package ingress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
)

func TestLANSubjects(t *testing.T) {
	hosts := []string{"a.home.example.com", "b.home.example.com", "home.example.com", "x.y.home.example.com", "other.example.com"}
	subjects, perHost := lanSubjects(hosts, "home.example.com", true)
	if want := []string{"home.example.com", "x.y.home.example.com", "other.example.com", "*.home.example.com"}; !slices.Equal(subjects, want) {
		t.Errorf("subjects = %v, want %v", subjects, want)
	}
	if want := []string{"home.example.com", "x.y.home.example.com"}; !slices.Equal(perHost, want) {
		t.Errorf("perHost = %v, want %v", perHost, want)
	}
	for name, off := range map[string]struct {
		domain string
		dns    bool
	}{"no domain": {"", true}, "no provider": {"home.example.com", false}} {
		got, per := lanSubjects(hosts, off.domain, off.dns)
		if !slices.Equal(got, hosts) || per != nil {
			t.Errorf("%s: got %v %v, want hosts unchanged", name, got, per)
		}
	}
}

func TestLocalHostsAnswerOnlyTheLocalNetwork(t *testing.T) {
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "s", ListenAddr: ":443", TunnelClient: true, Firewall: true,
		Routes: []ProxyRoute{
			{Hosts: []string{"app.example.com", "Photos.local"}, BackendDial: "127.0.0.1:8080"},
			{Hosts: []string{"photos.local"}, BackendDial: "127.0.0.1:8081"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := cfg.Apps.HTTP.Servers["s"].Routes
	guard := routes[2]
	if _, ok := routes[0].Handle[0].(TunnelClientHandler); !ok || len(guard.Match) != 1 || !slices.Equal(guard.Match[0].Host, []string{"photos.local"}) || len(guard.Match[0].Not) != 1 {
		t.Fatalf("the guard must follow the tunnel handler and name each .local host once: %+v", guard)
	}
	if h, ok := guard.Handle[0].(StaticResponseHandler); !ok || h.StatusCode != http.StatusForbidden {
		t.Errorf("handler: %+v", guard.Handle)
	}
	near := guard.Match[0].Not[0]
	remote, client := caddyhttp.MatchRemoteIP{Ranges: near.RemoteIP.Ranges}, caddyhttp.MatchClientIP{Ranges: near.ClientIP.Ranges}
	if err := errors.Join(remote.Provision(caddyCtx()), client.Provision(caddyCtx())); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		peer, visitor string
		allowed       bool
	}{
		{"192.168.1.50", "192.168.1.50", true},
		{"10.1.2.3", "10.1.2.3", true},
		{"127.0.0.1", "127.0.0.1", true},
		{"::1", "::1", true},
		{"203.0.113.9", "203.0.113.9", false},
		{"2001:db8::1", "2001:db8::1", false},
		{"172.17.0.5", "203.0.113.9", false},
		{"203.0.113.9", "192.168.1.50", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = net.JoinHostPort(tc.peer, "4000")
		r = r.WithContext(context.WithValue(r.Context(), caddyhttp.VarsCtxKey, map[string]any{caddyhttp.ClientIPVarKey: tc.visitor}))
		if got := remote.Match(r) && client.Match(r); got != tc.allowed {
			t.Errorf("peer %s visitor %s: allowed %v, want %v", tc.peer, tc.visitor, got, tc.allowed)
		}
	}
	if _, ok := lanOnlyRoute([]string{"app.example.com", "notlocal", "x.local.example.com"}); ok {
		t.Error("other hosts stay public")
	}
}
