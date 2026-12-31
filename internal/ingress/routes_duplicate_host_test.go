package ingress

import (
	"strings"
	"testing"
)

// A static site and its same named app can both route one host; a repeated TLS
// subject makes Caddy reject the config, which takes down every route.
func TestBuildRoutesConfigRepeatedHostHasOneTLSSubject(t *testing.T) {
	for _, acme := range []bool{false, true} {
		cfg, err := BuildRoutesConfig(RoutesOptions{
			ServerName:   "main",
			ListenAddr:   ":8443",
			TLS:          true,
			ACMEEnabled:  acme,
			ACMEEmail:    "ops@acme-corp.io",
			StaticRoutes: []StaticRoute{{Hosts: []string{"site.example.org"}, RootDir: "/data/static/site/1"}},
			HoldRoutes:   []HoldRoute{{Hosts: []string{"Site.example.org"}}},
		})
		if err != nil {
			t.Fatalf("acme=%v: BuildRoutesConfig: %v", acme, err)
		}
		seen := map[string]int{}
		for _, p := range cfg.Apps.TLS.Automation.Policies {
			for _, s := range p.Subjects {
				seen[strings.ToLower(s)]++
			}
		}
		if seen["site.example.org"] != 1 {
			t.Errorf("acme=%v: subject count = %d, want 1", acme, seen["site.example.org"])
		}
	}
}
