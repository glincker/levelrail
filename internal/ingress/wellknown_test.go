package ingress

import (
	"testing"

	"github.com/glincker/levelrail/internal/wellknown"
)

func TestPrependWellKnown_OnlyRoutedHostsOfTheOwningApp(t *testing.T) {
	base := []Route{{Match: []Matcher{{Host: []string{"a.example.com"}}}}}
	files := []WellKnownFile{
		{App: "web", Host: "a.example.com", Kind: wellknown.KindSecurityTxt, Content: "Contact: {env.SECRET}"},
		{App: "old", Host: "a.example.com", Kind: wellknown.KindAssetLinks, Content: "[]"},
		{App: "web", Host: "unrouted.example.com", Kind: wellknown.KindSecurityTxt, Content: "x"},
		{App: "web", Host: "a.example.com", Kind: "robots.txt", Content: "x"},
	}
	got := prependWellKnown(base, files, []string{"a.example.com"}, map[string]string{"a.example.com": "web", "unrouted.example.com": "web"})
	if len(got) != 2 {
		t.Fatalf("routes = %d, want the one file route and the host route", len(got))
	}
	m := got[0].Match[0]
	if m.Host[0] != "a.example.com" || m.Path[0] != "/.well-known/security.txt" {
		t.Fatalf("matcher = %+v", m)
	}
	h, ok := got[0].Handle[0].(StaticResponseHandler)
	if !ok || h.Body != `Contact: \{env.SECRET\}` {
		t.Fatalf("handler = %+v, want placeholders escaped", got[0].Handle[0])
	}
	if h.Headers["Content-Type"][0] != "text/plain; charset=utf-8" {
		t.Fatalf("content type = %v", h.Headers)
	}
	if h.Headers["X-Content-Type-Options"][0] != "nosniff" {
		t.Fatalf("headers = %v, want nosniff", h.Headers)
	}
}

func TestBuildRoutesConfig_WellKnownSitsAheadOfTheHostRoute(t *testing.T) {
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "srv", ListenAddr: ":8443",
		Routes:    []ProxyRoute{{Hosts: []string{"a.example.com"}, BackendDial: "127.0.0.1:3000"}},
		HostApps:  map[string]string{"a.example.com": "web"},
		WellKnown: []WellKnownFile{{App: "web", Host: "a.example.com", Kind: wellknown.KindSecurityTxt, Content: "x"}},
	})
	if err != nil {
		t.Fatalf("BuildRoutesConfig() error = %v", err)
	}
	routes := cfg.Apps.HTTP.Servers["srv"].Routes
	if len(routes) < 2 || len(routes[0].Match) != 1 || len(routes[0].Match[0].Path) == 0 {
		t.Fatalf("routes = %+v, want the file route first", routes)
	}
}

func TestBuildRoutesConfig_WildcardFileStaysOffExactHosts(t *testing.T) {
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "srv", ListenAddr: ":8443",
		Routes: []ProxyRoute{
			{Hosts: []string{"*.example.com"}, BackendDial: "127.0.0.1:3000"},
			{Hosts: []string{"api.example.com"}, BackendDial: "127.0.0.1:3001"},
			{Hosts: []string{"dashboard.example.com"}, BackendDial: "127.0.0.1:8080"},
		},
		HostApps:  map[string]string{"*.example.com": "web", "api.example.com": "api"},
		WellKnown: []WellKnownFile{{App: "web", Host: "*.example.com", Kind: wellknown.KindSecurityTxt, Content: "x"}},
	})
	if err != nil {
		t.Fatalf("BuildRoutesConfig() error = %v", err)
	}
	file, exact := -1, map[string]int{}
	for i, r := range cfg.Apps.HTTP.Servers["srv"].Routes {
		for _, m := range r.Match {
			for _, h := range m.Host {
				if h == "*.example.com" && len(m.Path) > 0 {
					file = i
				} else if !IsWildcardDomain(h) {
					exact[h] = i
				}
			}
		}
	}
	for _, host := range []string{"api.example.com", "dashboard.example.com"} {
		if at, ok := exact[host]; !ok || file < 0 || at > file {
			t.Errorf("%s route at %d, wildcard file at %d: the exact host must come first", host, at, file)
		}
	}
}
