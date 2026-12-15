package ingress

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/caddyserver/caddy/v2"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

// TestHeaderRoutesValidateInCaddy hands the generated header matchers to
// Caddy itself, so a shape its matcher modules reject fails here and not at apply time.
func TestHeaderRoutesValidateInCaddy(t *testing.T) {
	p := goldenPolicy()
	p.Policy.Forwarders.Rules = append(p.Policy.Forwarders.Rules, trafficpolicy.Forwarder{
		Match: trafficpolicy.Match{
			Kind: trafficpolicy.MatchPrefix, Path: "/hdr/",
			Headers: []trafficpolicy.HeaderMatch{
				{Name: "X-Tenant", Value: "acme"},
				{Name: "X-Version", Value: `^v[0-9]+$`, Regex: true},
			},
		},
		Action: trafficpolicy.ActionApp, App: "api",
	})
	cfg, err := BuildRoutesConfig(RoutesOptions{
		ServerName: "srv",
		ListenAddr: "127.0.0.1:0",
		Routes: []ProxyRoute{{
			Hosts: []string{"app.example.com"}, BackendDial: "127.0.0.1:9000", Policy: p,
		}},
	})
	if err != nil {
		t.Fatalf("BuildRoutesConfig() error = %v", err)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"header_regexp"`) || !strings.Contains(string(raw), `"header":`) {
		t.Fatal("generated config lacks the header matchers under test")
	}
	var cc caddy.Config
	if err := json.Unmarshal(raw, &cc); err != nil {
		t.Fatalf("caddy config decode: %v", err)
	}
	if err := caddy.Validate(&cc); err != nil {
		t.Fatalf("caddy rejected the generated config: %v", err)
	}
}
