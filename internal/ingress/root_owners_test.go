package ingress

import (
	"testing"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestRootOwnerOnlyWhenSlashReachesTheApp(t *testing.T) {
	forward := func(kind, path string) *RoutePolicy {
		return &RoutePolicy{Policy: trafficpolicy.Policy{Forwarders: &trafficpolicy.Forwarders{Rules: []trafficpolicy.Forwarder{
			{Match: trafficpolicy.Match{Kind: kind, Path: path}, Action: trafficpolicy.ActionApp, App: "other"},
		}}}}
	}
	route := func(host, dial string, p *RoutePolicy) ProxyRoute {
		return ProxyRoute{Hosts: []string{host}, BackendDial: dial, Policy: p}
	}
	PublishRootOwners([]ProxyRoute{
		route("Own.test", "127.0.0.1:1", nil),
		route("api.test", "127.0.0.1:1", forward(trafficpolicy.MatchPrefix, "/api")),
		route("prefix.test", "127.0.0.1:1", forward(trafficpolicy.MatchPrefix, "/")),
		route("exact.test", "127.0.0.1:1", forward(trafficpolicy.MatchExact, "/")),
		route("regex.test", "127.0.0.1:1", forward(trafficpolicy.MatchRegex, "^/")),
		route("asleep.test", "", nil),
		route("dash.test", "127.0.0.1:1", nil),
		route("moved.test", "127.0.0.1:1", nil),
	}, map[string]string{
		"own.test": "web", "api.test": "web", "prefix.test": "web", "exact.test": "web",
		"regex.test": "web", "asleep.test": "web", "moved.test": "web", "*.wild.test": "other",
	}, []RedirectRoute{{Hosts: []string{"moved.test"}}})
	t.Cleanup(func() { PublishRootOwners(nil, nil, nil) })

	for host, want := range map[string]string{
		"own.test": "web", "api.test": "web", "prefix.test": "", "exact.test": "", "regex.test": "",
		"asleep.test": "", "dash.test": "", "moved.test": "", "gone.wild.test": "",
	} {
		if app, known := RootOwner(host); app != want || known != (want != "") {
			t.Errorf("RootOwner(%s) = %q, %v, want %q", host, app, known, want)
		}
	}
}
