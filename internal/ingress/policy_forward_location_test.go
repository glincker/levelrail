package ingress

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"testing"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp/headers"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// rewrittenLocation runs the compiled response ops through Caddy's own header code.
func rewrittenLocation(t *testing.T, f trafficpolicy.Forwarder, target trafficpolicy.ResolvedTarget, location string) string {
	t.Helper()
	p := &RoutePolicy{Targets: map[string]trafficpolicy.ResolvedTarget{f.URL: target}}
	handle := p.forwardHandle(f, 0)
	rp, ok := handle[len(handle)-1].(forwardProxyHandler)
	if !ok {
		t.Fatalf("last handler = %T, want reverse_proxy", handle[len(handle)-1])
	}
	hdr := http.Header{"Location": {location}}
	if rp.Headers == nil || rp.Headers.Response == nil {
		return location
	}
	raw, err := json.Marshal(rp.Headers.Response)
	if err != nil {
		t.Fatal(err)
	}
	var ops headers.RespHeaderOps
	if err := json.Unmarshal(raw, &ops); err != nil {
		t.Fatal(err)
	}
	if err := ops.Provision(caddy.Context{}); err != nil {
		t.Fatalf("caddy rejected the replacement: %v", err)
	}
	ops.ApplyTo(hdr, caddy.NewReplacer())
	return hdr.Get("Location")
}

func TestForwardLocationRewrite(t *testing.T) {
	addr := netip.MustParseAddr("93.184.216.34")
	target := trafficpolicy.ResolvedTarget{Scheme: "https", Host: "org.github.io", Port: "443", Addr: addr, BasePath: "/repo", ServerName: "org.github.io"}
	stripped := trafficpolicy.Forwarder{
		Match: trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: "/docs"}, Action: trafficpolicy.ActionURL,
		URL: "https://org.github.io/repo", StripPrefix: true,
	}
	kept := stripped
	kept.StripPrefix = false
	root := target
	root.BasePath = ""
	custom := stripped
	custom.Host, custom.HostValue = trafficpolicy.HostCustom, "pages.example.net"
	plain := target
	plain.Scheme, plain.Port = "http", "80"
	plainAlt := plain
	plainAlt.Port = "8080"
	customPlainAlt := custom
	customPlainAlt.URL = "http://org.github.io:8080/repo"

	for _, tc := range []struct {
		name   string
		f      trafficpolicy.Forwarder
		target trafficpolicy.ResolvedTarget
		in     string
		want   string
	}{
		{"absolute under base", stripped, target, "https://org.github.io/repo/guide/", "/docs/guide/"},
		{"absolute http and default port", stripped, target, "http://ORG.github.io:443/repo/a?x=1", "/docs/a?x=1"},
		{"protocol relative", stripped, target, "//org.github.io/repo/a", "/docs/a"},
		{"absolute bare base", stripped, target, "https://org.github.io/repo", "/docs"},
		{"relative under base", stripped, target, "/repo/guide/", "/docs/guide/"},
		{"relative bare base", stripped, target, "/repo", "/docs"},
		{"custom host origin", custom, target, "https://pages.example.net/repo/a", "/docs/a"},
		{"no strip keeps path", kept, target, "/repo/docs/a", "/docs/a"},
		{"strip without base", stripped, root, "/guide", "/docs/guide"},
		{"kept path without base", kept, root, "https://org.github.io/docs/a", "/docs/a"},
		{"kept bare base", kept, target, "/repo", "/"},
		{"kept bare base with query", kept, target, "/repo?a=1", "/?a=1"},
		{"kept base removed once", kept, target, "/repo/repo/x", "/repo/x"},
		// The result always starts with exactly one slash.
		{"kept extra slash", kept, target, "/repo//other.example/x/", "/other.example/x/"},
		{"kept backslash", kept, target, `/repo/\other.example/`, "/other.example/"},
		{"kept tab between slashes", kept, target, "/repo/\t/other.example/", "/other.example/"},
		{"kept absolute extra slash", kept, target, "https://org.github.io/repo//x", "/x"},
		{"kept absolute extra slash without base", kept, root, "https://org.github.io//x", "/x"},
		{"strip with extra slash", stripped, target, "/repo//x", "/docs//x"},
		// Moving visitors to https cannot be hidden: the target would answer the same again.
		{"http target moves to https", stripped, plain, "https://org.github.io/repo/a", "https://org.github.io/repo/a"},
		{"http target stays on http", stripped, plain, "http://org.github.io:80/repo/a", "/docs/a"},
		{"http target on its own port", stripped, plainAlt, "https://org.github.io:8080/repo/a", "/docs/a"},
		{"custom host behind a plain port moves to https", customPlainAlt, plainAlt, "https://pages.example.net/repo/a", "https://pages.example.net/repo/a"},
		{"custom host behind a plain port on 443", customPlainAlt, plainAlt, "//pages.example.net:443/repo/a", "//pages.example.net:443/repo/a"},
		{"custom host behind a plain port stays on http", customPlainAlt, plainAlt, "http://pages.example.net/repo/a", "/docs/a"},
		// Refusals: anything that is not this target stays as the upstream sent it.
		{"other host", stripped, target, "https://login.example.org/repo/a", "https://login.example.org/repo/a"},
		{"lookalike host", stripped, target, "https://org.github.io.evil.example/repo/a", "https://org.github.io.evil.example/repo/a"},
		{"other port", stripped, target, "https://org.github.io:8443/repo/a", "https://org.github.io:8443/repo/a"},
		{"outside base", stripped, target, "/repository", "/repository"},
		{"protocol relative other host", stripped, root, "//cdn.example.org/a", "//cdn.example.org/a"},
		{"relative to current", stripped, target, "guide/", "guide/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := rewrittenLocation(t, tc.f, tc.target, tc.in); got != tc.want {
				t.Errorf("Location %q became %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestForwardLocationRewrite_NotForApps(t *testing.T) {
	p := &RoutePolicy{AppDials: map[string]string{"api": "127.0.0.1:9001"}}
	handle := p.forwardHandle(trafficpolicy.Forwarder{
		Match: trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: "/api"}, Action: trafficpolicy.ActionApp, App: "api", StripPrefix: true,
	}, 0)
	if rp := handle[len(handle)-1].(forwardProxyHandler); rp.Headers != nil && rp.Headers.Response != nil {
		t.Errorf("app forwarder rewrites response headers: %+v", rp.Headers.Response)
	}
}

func TestForwardHostHeader(t *testing.T) {
	for _, tc := range []struct {
		target trafficpolicy.ResolvedTarget
		want   string
	}{
		{trafficpolicy.ResolvedTarget{Scheme: "https", Host: "org.github.io", Port: "443"}, "org.github.io"},
		{trafficpolicy.ResolvedTarget{Scheme: "http", Host: "org.github.io", Port: "8080"}, "org.github.io:8080"},
		{trafficpolicy.ResolvedTarget{Scheme: "https", Host: "2606:4700::1111", Port: "443"}, "[2606:4700::1111]"},
		{trafficpolicy.ResolvedTarget{Scheme: "https", Host: "2606:4700::1111", Port: "8443"}, "[2606:4700::1111]:8443"},
	} {
		if got := upstreamHostPort(tc.target); got != tc.want {
			t.Errorf("Host for %s:%s = %q, want %q", tc.target.Host, tc.target.Port, got, tc.want)
		}
	}
}
