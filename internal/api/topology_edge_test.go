package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestTopologyExternalHostStripsSecrets(t *testing.T) {
	h, ok := externalHost("https://API.Example.com.:8443/v1/x?token=abc")
	if !ok || h != "api.example.com" {
		t.Fatalf("host = %q ok=%v", h, ok)
	}
	if h, ok := externalHost("https://bücher.example.com/"); !ok || h != "xn--bcher-kva.example.com" {
		t.Fatalf("unicode host = %q ok=%v", h, ok)
	}
	bad := []string{
		"sk_live_abc", "http://localhost/x", "redis://cache:6379", "host.example.com:5432",
		"http://10.0.0.5", "http://127.0.0.1:8080/x", "http://[::ffff:10.1.2.3]/", "http://[::1]:80",
		"http://10.1/x", "http://db.default.svc", "http://nas.lan", "http://git.corp",
		"http://box.localdomain", "http://router.home", "http://wiki.intranet", "http://x.private",
		"http://api.test", "http://foo.home.arpa", "http://a.internal",
		"https://tok.en#@host.example.com", "https://" + "u" + ":" + "p" + "@api.example.com/",
		"https://api.example.com/#frag", "https://evil.example.com\\@good.example.com/",
	}
	for _, b := range bad {
		if h, ok := externalHost(b); ok {
			t.Fatalf("%q should not yield a host, got %q", b, h)
		}
	}
}

func TestTopologyExternalNodesHiddenAndCapped(t *testing.T) {
	g := topologyGraph{Nodes: []topologyNode{{ID: "app:web", Kind: TopologyKindApp, Label: "web"}}}
	svcs := []store.DesiredService{
		{Name: "web", Env: map[string]string{"A": "https://a.example.com/p?k=1", "B": "https://b.example.com", "C": "https://c.example.com"}},
		{Name: "hidden", Env: map[string]string{"X": "https://hidden.example.org"}},
	}
	addExternalNodes(&g, svcs, 10, 2)
	var labels []string
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindExternal {
			labels = append(labels, n.Label)
			if strings.ContainsAny(n.Label, "@/?") {
				t.Fatalf("label leaks: %q", n.Label)
			}
		}
	}
	if len(labels) != 2 || labels[0] != "a.example.com" || labels[1] != "b.example.com" {
		t.Fatalf("labels = %v", labels)
	}
}

func TestTopologyTunnelFirewallNodes(t *testing.T) {
	g := topologyGraph{Nodes: []topologyNode{{ID: "domain:a.io", Kind: TopologyKindDomain, Label: "a.io"}, {ID: ingressNodeID, Kind: TopologyKindIngress}}}
	addTunnelNode(&g, true)
	rules := []store.FirewallRule{{Port: 443, Action: store.FirewallRuleActionAllow}, {Port: 22, Action: store.FirewallRuleActionAllow}, {Port: 9, Action: store.FirewallRuleActionDeny}}
	addFirewallNode(&g, len(rules), allowedPorts(rules), 1, 20)
	byID := map[string]topologyNode{}
	for _, n := range g.Nodes {
		byID[n.ID] = n
	}
	if byID[tunnelNodeID].Facts == nil || *byID[tunnelNodeID].Facts.LinkCount != 1 {
		t.Fatalf("tunnel = %+v", byID[tunnelNodeID])
	}
	fw := byID[firewallNodeID].Facts
	if fw == nil || *fw.RuleCount != 4 || fw.OpenPorts != "22,443" {
		t.Fatalf("firewall = %+v", fw)
	}
}

type tunnelOnStub struct{ CloudflareTunnelStore }

func (tunnelOnStub) GetCloudflareTunnelSettings(context.Context) (store.CloudflareTunnelSettings, error) {
	return store.CloudflareTunnelSettings{Enabled: true}, nil
}

func TestTopologyNonRootSeesNoTunnelOrFirewall(t *testing.T) {
	rt := &Router{cloudflareTunnel: tunnelOnStub{}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/topology", nil)
	for _, root := range []bool{false, true} {
		g := topologyGraph{Nodes: []topologyNode{{ID: "domain:a.io", Kind: TopologyKindDomain, Label: "a.io"}}}
		rt.addBoundaryNodes(req, &g, nil, root)
		found := false
		for _, n := range g.Nodes {
			found = found || n.Kind == TopologyKindTunnel
		}
		if found != root {
			t.Fatalf("root=%v tunnel present=%v", root, found)
		}
	}
}

func TestTopologyExternalSkipsOwnDomainVariants(t *testing.T) {
	g := topologyGraph{Nodes: []topologyNode{
		{ID: "app:web", Kind: TopologyKindApp, Label: "web"},
		{ID: "domain:b", Kind: TopologyKindDomain, Label: "Bücher.Example.com."},
	}}
	svcs := []store.DesiredService{{Name: "web", Env: map[string]string{"A": "https://xn--bcher-kva.example.com", "B": "https://bücher.example.com."}}}
	addExternalNodes(&g, svcs, 10, 10)
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindExternal {
			t.Fatalf("own domain leaked as external: %q", n.Label)
		}
	}
}

type topologyEnvSettingsStub struct {
	appEnvSettingsStore
	all map[string]store.AppEnvSettings
	err error
}

func (s topologyEnvSettingsStub) ListAppEnvSettings(context.Context) (map[string]store.AppEnvSettings, error) {
	return s.all, s.err
}

func externalLabels(rt *Router, req *http.Request, svcs []store.DesiredService) []string {
	g := topologyGraph{}
	for _, s := range svcs {
		g.Nodes = append(g.Nodes, topologyNode{ID: appNodeID(s.Name), Kind: TopologyKindApp, Label: s.Name})
	}
	rt.addBoundaryNodes(req, &g, svcs, false)
	var out []string
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindExternal {
			out = append(out, n.Label)
		}
	}
	return out
}

func TestTopologyExternalHonorsEnvRedaction(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/topology", nil)
	svcs := []store.DesiredService{{Name: "web", Env: map[string]string{
		"DATABASE_URL": "postgres://db.example.com/app",
		"API_BASE":     "https://api.example.com",
		"HOOK":         "https://hooks.example.com/x",
	}}}
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rt.envProtect.settings = topologyEnvSettingsStub{all: map[string]store.AppEnvSettings{"web": {AppName: "web", SensitiveOverrides: map[string]bool{"HOOK": true}}}}
	got := externalLabels(rt, req, svcs)
	if len(got) != 1 || got[0] != "api.example.com" {
		t.Fatalf("labels = %v, want only api.example.com", got)
	}

	rt.envProtect.settings = topologyEnvSettingsStub{err: errors.New("settings unavailable")}
	if got := externalLabels(rt, req, svcs); len(got) != 0 {
		t.Fatalf("settings error must hide every key, got %v", got)
	}
}

type topologyEnvKindsStub struct {
	AIControlStore
	kinds map[string]string
}

func (s topologyEnvKindsStub) EnvironmentRefsOfApps(_ context.Context, names []string) (map[string]*store.EnvironmentRef, error) {
	out := map[string]*store.EnvironmentRef{}
	for _, n := range names {
		out[n] = &store.EnvironmentRef{Kind: s.kinds[n]}
	}
	return out, nil
}

func TestTopologyExternalSkipsProductionForRestrictedAgent(t *testing.T) {
	svcs := []store.DesiredService{
		{Name: "prod", Env: map[string]string{"API_BASE": "https://prod.example.com"}},
		{Name: "dev", Env: map[string]string{"API_BASE": "https://dev.example.com"}},
	}
	rt := &Router{aiControl: topologyEnvKindsStub{kinds: map[string]string{"prod": agentProductionEnvKind, "dev": "development"}}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/topology", nil)
	req = req.WithContext(context.WithValue(req.Context(), tokenIdentityKey{}, &store.APIToken{AgentID: "agent-1"}))
	got := externalLabels(rt, req, svcs)
	if len(got) != 1 || got[0] != "dev.example.com" {
		t.Fatalf("restricted agent labels = %v, want only dev.example.com", got)
	}
	plain := httptest.NewRequest(http.MethodGet, "/api/v1/topology", nil)
	if got := externalLabels(rt, plain, svcs); len(got) != 2 {
		t.Fatalf("unrestricted labels = %v, want both", got)
	}
}

type firewallSummaryStub struct {
	FirewallRuleStore
	t *testing.T
}

func (s firewallSummaryStub) ListFirewallRules(context.Context) ([]store.FirewallRule, error) {
	s.t.Fatal("topology must use the bounded summary, not list every rule")
	return nil, nil
}

func (firewallSummaryStub) FirewallRuleSummary(_ context.Context, portMax int) (int, []int, error) {
	return 7, []int{22, 443}[:min(2, portMax)], nil
}

func TestTopologyFirewallUsesCountQuery(t *testing.T) {
	rt := &Router{firewallRules: firewallSummaryStub{t: t}}
	g := topologyGraph{Nodes: []topologyNode{{ID: ingressNodeID, Kind: TopologyKindIngress}}}
	rt.addBoundaryNodes(httptest.NewRequest(http.MethodGet, "/api/v1/topology", nil), &g, nil, true)
	for _, n := range g.Nodes {
		if n.ID == firewallNodeID {
			if *n.Facts.RuleCount != 7 || n.Facts.OpenPorts != "22,443" {
				t.Fatalf("firewall facts = %+v", n.Facts)
			}
			return
		}
	}
	t.Fatal("firewall node missing")
}

func TestTopologyExternalHostSchemeAndNumericNames(t *testing.T) {
	accepted := []string{"https://api.example.com/x", "http://api.example.com:8080", "HTTPS://api.example.com/x"}
	for _, in := range accepted {
		if _, ok := externalHost(in); !ok {
			t.Errorf("want accepted: %q", in)
		}
	}
	rejected := []string{
		"redis://cache.example.com:6379", "ftp://files.example.com", "ldap://dir.example.com", "x://a.example.com",
		"FTP://files.example.com", "Redis://cache.example.com",
		"http://10.0.0.0x5", "http://0x7f.0x1", "http://1.2.3.4.nip.io", "http://a.1.2.3.4.nip.io",
		"http://abcdefghijklmnop.onion", "http://svc.alt",
	}
	for _, in := range rejected {
		if h, ok := externalHost(in); ok {
			t.Errorf("want rejected: %q got %q", in, h)
		}
	}
}
