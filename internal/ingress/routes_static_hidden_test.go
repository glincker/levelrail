package ingress

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildRoutesConfig_HiddenStaticRoute(t *testing.T) {
	for _, hidden := range []bool{true, false} {
		cfg, err := BuildRoutesConfig(RoutesOptions{
			ServerName:   "s",
			ListenAddr:   ":443",
			StaticRoutes: []StaticRoute{{Hosts: []string{"pr-3.example.com"}, RootDir: "/srv/site", Hidden: hidden}},
		})
		if err != nil {
			t.Fatalf("hidden=%v: %v", hidden, err)
		}
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatalf("hidden=%v: %v", hidden, err)
		}
		for _, want := range []string{"/robots.txt", "X-Robots-Tag"} {
			if got := strings.Contains(string(raw), want); got != hidden {
				t.Errorf("hidden=%v: config has %s = %v", hidden, want, got)
			}
		}
	}
}
