package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildProxyConfigFiltersAndRedacts(t *testing.T) {
	hp := 8081
	svcs := []store.DesiredService{
		{Name: "web", NodeID: "n1", Port: 3000, HostPort: &hp, BindAddress: "private", Domains: []string{"Web.example.com"}, Env: map[string]string{"TOKEN": "s3cret"},
			PublishedPorts: []store.PublishedPort{{ContainerPort: 53, HostPort: 5353}, {ContainerPort: 51820, HostPort: 51820, Protocol: "udp"}}},
		{Name: "api", NodeID: "n2", Port: 8080, BindAddress: "public", Domains: []string{"api.example.com"}},
	}
	certs := map[string]proxyCertInfo{"web.example.com": {Status: "healthy", Source: "acme"}}
	all := buildProxyConfig(svcs, "", "", map[string]string{"n1": "one"}, certs)
	if len(all.Routes) != 2 || len(all.Ports) != 4 {
		t.Fatalf("routes=%d ports=%d", len(all.Routes), len(all.Ports))
	}
	for _, r := range all.Routes {
		if strings.Contains(r.Snippet, "s3cret") {
			t.Fatal("secret leaked into snippet")
		}
	}
	web := buildProxyConfig(svcs, "web", "", nil, certs)
	if len(web.Routes) != 1 || web.Routes[0].TLSStatus != "healthy" || web.Ports[0].Protocol != "tcp" || web.Ports[2].Protocol != "udp" {
		t.Fatalf("app filter wrong: %+v", web)
	}
	if got := buildProxyConfig(svcs, "", "n2", nil, certs); len(got.Routes) != 1 || got.Routes[0].App != "api" {
		t.Fatalf("node filter wrong: %+v", got)
	}
}
