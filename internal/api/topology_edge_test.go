package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestTopologyExternalHostStripsSecrets(t *testing.T) {
	h, ok := externalHost("https://" + "user" + ":" + "pw" + "@API.Example.com:8443/v1/x?token=abc#f")
	if !ok || h != "api.example.com" {
		t.Fatalf("host = %q ok=%v", h, ok)
	}
	for _, bad := range []string{"sk_live_abc", "http://localhost/x", "redis://cache:6379", "host.example.com:5432"} {
		if _, ok := externalHost(bad); ok {
			t.Fatalf("%q should not yield a host", bad)
		}
	}
}

func TestTopologyExternalNodesHiddenAndCapped(t *testing.T) {
	g := topologyGraph{Nodes: []topologyNode{{ID: "app:web", Kind: TopologyKindApp, Label: "web"}}}
	svcs := []store.DesiredService{
		{Name: "web", Env: map[string]string{"A": "https://" + "u" + ":" + "p" + "@a.example.com/p?k=1", "B": "https://b.example.com", "C": "https://c.example.com"}},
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
	addFirewallNode(&g, rules, 1, 20)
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
