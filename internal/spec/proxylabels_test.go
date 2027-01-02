package spec

import (
	"reflect"
	"testing"
)

// Break: a path or combined rule is suggested as a plain domain, or access control goes unreported.
func TestParseProxyLabels(t *testing.T) {
	got := ParseProxyLabels(map[string]string{
		"traefik.http.routers.a.rule":                           "Host(`Plain.example.com`)",
		"traefik.http.routers.b.rule":                           "Host(`api.example.com`) && PathPrefix(`/v1`)",
		"traefik.http.services.a.loadbalancer.server.port":      "3000",
		"traefik.http.middlewares.lock.ipAllowList.sourcerange": "10.0.0.0/8",
	})
	want := ProxyLabels{
		Hosts:          []string{"plain.example.com", "api.example.com"},
		PlainHosts:     []string{"plain.example.com"},
		Port:           3000,
		UncarriedRules: []string{"traefik.http.routers.b.rule"},
		AccessControls: []string{"ipallowlist"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}
