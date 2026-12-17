package api

import (
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Kinds and edges for the project boundary: a tunnel in front of the
// domains, the firewall around the ingress, and hosts the apps reach out to.
const (
	TopologyKindTunnel   = "tunnel"
	TopologyKindFirewall = "firewall"
	TopologyKindExternal = "external"

	TopologyEdgeTunnelFor    = "tunnel_for"
	TopologyEdgeFilters      = "filters"
	TopologyEdgeEnvReference = "env_reference"
)

const (
	defaultTopologyExternalMax     = 50
	defaultTopologyEnvScanMax      = 200
	defaultTopologyFirewallPortMax = 20
)

func topologyEnvInt(name string, def int) int {
	// ref: 46eba7a64bbe
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func topologyExternalMax() int {
	return topologyEnvInt("LEVELRAIL_TOPOLOGY_EXTERNAL_MAX", defaultTopologyExternalMax)
}
func topologyEnvScanMax() int {
	return topologyEnvInt("LEVELRAIL_TOPOLOGY_ENV_SCAN_MAX", defaultTopologyEnvScanMax)
}
func topologyFirewallPortMax() int {
	return topologyEnvInt("LEVELRAIL_TOPOLOGY_FIREWALL_PORT_MAX", defaultTopologyFirewallPortMax)
}

const (
	tunnelNodeID   = "tunnel:cloudflare"
	firewallNodeID = "firewall:host"
)

func externalNodeID(host string) string { return "external:" + host }

// addTunnelNode shows the configured tunnel with a tunnel_for edge to each
// domain node; nothing is added without an enabled tunnel and a domain.
func addTunnelNode(g *topologyGraph, enabled bool) {
	if !enabled {
		return
	}
	var domains []string
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindDomain {
			domains = append(domains, n.ID)
		}
	}
	if len(domains) == 0 {
		return
	}
	links := len(domains)
	g.Nodes = append(g.Nodes, topologyNode{ID: tunnelNodeID, Kind: TopologyKindTunnel, Label: "tunnel", Facts: &topologyFacts{State: "enabled", LinkCount: &links}})
	for _, d := range domains {
		g.Edges = append(g.Edges, topologyEdge{From: tunnelNodeID, To: d, Kind: TopologyEdgeTunnelFor})
	}
	sortTopologyGraph(g)
}

// addFirewallNode summarizes stored host and edge rules: a total count and
// the distinct allowed ports, capped at portMax.
func addFirewallNode(g *topologyGraph, host []store.FirewallRule, edgeCount, portMax int) {
	total := len(host) + edgeCount
	if total == 0 {
		return
	}
	seen := map[int]bool{}
	var ports []int
	for _, r := range host {
		if r.Action == store.FirewallRuleActionAllow && r.Port > 0 && !seen[r.Port] {
			seen[r.Port] = true
			ports = append(ports, r.Port)
		}
	}
	sort.Ints(ports)
	if len(ports) > portMax {
		ports = ports[:portMax]
	}
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = strconv.Itoa(p)
	}
	g.Nodes = append(g.Nodes, topologyNode{ID: firewallNodeID, Kind: TopologyKindFirewall, Label: "firewall", Facts: &topologyFacts{RuleCount: &total, OpenPorts: strings.Join(parts, ",")}})
	for _, n := range g.Nodes {
		if n.ID == ingressNodeID {
			g.Edges = append(g.Edges, topologyEdge{From: firewallNodeID, To: ingressNodeID, Kind: TopologyEdgeFilters})
			break
		}
	}
	sortTopologyGraph(g)
}

// externalHost returns only the lowercase hostname of a URL-shaped env
// value. Userinfo, path, query and port are dropped; anything that is not a
// URL with an outside multi-label host yields false.
func externalHost(raw string) (string, bool) {
	if !strings.Contains(raw, "://") {
		return "", false
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", false
	}
	h := strings.ToLower(u.Hostname())
	if h == "" || !strings.Contains(h, ".") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") {
		return "", false
	}
	return h, true
}

// addExternalNodes adds a host-only node for outside hosts named in env of
// apps already in the graph (so hidden apps contribute nothing). Hosts the
// project owns are skipped. Env keys scanned per app and nodes are capped.
func addExternalNodes(g *topologyGraph, services []store.DesiredService, scanMax, limit int) {
	visible := map[string]bool{}
	own := map[string]bool{}
	for _, n := range g.Nodes {
		switch n.Kind {
		case TopologyKindApp:
			visible[n.Label] = true
		case TopologyKindDomain:
			own[strings.ToLower(n.Label)] = true
		}
	}
	refs := map[string]map[string]bool{}
	for _, s := range services {
		if !visible[s.Name] {
			continue
		}
		keys := make([]string, 0, len(s.Env))
		for k := range s.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) > scanMax {
			keys = keys[:scanMax]
		}
		for _, k := range keys {
			h, ok := externalHost(s.Env[k])
			if !ok || own[h] {
				continue
			}
			if refs[h] == nil {
				refs[h] = map[string]bool{}
			}
			refs[h][s.Name] = true
		}
	}
	hosts := make([]string, 0, len(refs))
	for h := range refs {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	if len(hosts) > limit {
		hosts = hosts[:limit]
	}
	for _, h := range hosts {
		links := len(refs[h])
		g.Nodes = append(g.Nodes, topologyNode{ID: externalNodeID(h), Kind: TopologyKindExternal, Label: h, Facts: &topologyFacts{LinkCount: &links}})
		for app := range refs[h] {
			g.Edges = append(g.Edges, topologyEdge{From: appNodeID(app), To: externalNodeID(h), Kind: TopologyEdgeEnvReference})
		}
	}
	sortTopologyGraph(g)
}

// addBoundaryNodes wires the three kinds in. Tunnel and firewall read
// settings only a root caller may see, so for anyone else they are skipped
// without a placeholder or count.
func (rt *Router) addBoundaryNodes(r *http.Request, g *topologyGraph, services []store.DesiredService, root bool) {
	if root {
		if rt.cloudflareTunnel != nil {
			if s, err := rt.cloudflareTunnel.GetCloudflareTunnelSettings(r.Context()); err == nil {
				addTunnelNode(g, s.Enabled)
			}
		}
		var rules []store.FirewallRule
		if rt.firewallRules != nil {
			if rows, err := rt.firewallRules.ListFirewallRules(r.Context()); err == nil {
				rules = rows
			}
		}
		edgeCount := 0
		if rt.edgeFW.store != nil {
			if c, err := rt.edgeFW.store.CountEdgeFirewallRules(r.Context()); err == nil {
				edgeCount = c
			}
		}
		addFirewallNode(g, rules, edgeCount, topologyFirewallPortMax())
	}
	addExternalNodes(g, services, topologyEnvScanMax(), topologyExternalMax())
}
