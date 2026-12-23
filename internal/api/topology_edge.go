package api

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/idna"

	"github.com/glincker/levelrail/internal/envredact"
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
func addFirewallNode(g *topologyGraph, hostCount int, ports []int, edgeCount, portMax int) {
	total := hostCount + edgeCount
	if total == 0 {
		return
	}
	ports = append([]int(nil), ports...)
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

// firewallRuleSummarizer is the bounded count the store offers, so the
// topology never loads every rule row just to count them.
type firewallRuleSummarizer interface {
	FirewallRuleSummary(ctx context.Context, portMax int) (int, []int, error)
}

func allowedPorts(rules []store.FirewallRule) []int {
	seen := map[int]bool{}
	var ports []int
	for _, r := range rules {
		if r.Action == store.FirewallRuleActionAllow && r.Port > 0 && !seen[r.Port] {
			seen[r.Port] = true
			ports = append(ports, r.Port)
		}
	}
	return ports
}

func (rt *Router) firewallSummary(ctx context.Context, portMax int) (int, []int) {
	if rt.firewallRules == nil {
		return 0, nil
	}
	if s, ok := rt.firewallRules.(firewallRuleSummarizer); ok {
		if n, ports, err := s.FirewallRuleSummary(ctx, portMax); err == nil {
			return n, ports
		}
		return 0, nil
	}
	// No bounded summary available: show no firewall node rather than list every rule.
	return 0, nil
}

// topologyPrivateSuffixes are names that never point at an outside service:
// RFC 6761 and RFC 8375 special-use zones plus common private DNS zones.
var topologyPrivateSuffixes = []string{
	".local", ".internal", ".localhost", ".test", ".example", ".invalid", ".arpa",
	".svc", ".lan", ".corp", ".localdomain", ".home", ".intranet", ".private",
	".onion", ".alt",
}

// normalizeTopologyHost lowercases, drops a trailing dot and converts to
// punycode so equal names compare equal; false for names that cannot convert.
func normalizeTopologyHost(h string) (string, bool) {
	h = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	if h == "" {
		return "", false
	}
	a, err := idna.Lookup.ToASCII(h)
	if err != nil || a == "" {
		return "", false
	}
	return strings.ToLower(a), true
}

// naiveAuthority is the text between "://" and the first path, query or
// fragment mark, used to catch values url.Parse reads differently.
func naiveAuthority(raw string) string {
	rest := raw[strings.Index(raw, "://")+3:]
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

// externalHost returns only the hostname of a URL-shaped env value. Values
// with userinfo or a fragment, IP literals, and private or special-use
// names yield false, as does anything url.Parse reads ambiguously.
func externalHost(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || (!strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https")) ||
		u.User != nil || u.Fragment != "" || strings.Contains(raw, "#") {
		return "", false
	}
	if !strings.EqualFold(naiveAuthority(raw), u.Host) {
		return "", false
	}
	if net.ParseIP(u.Hostname()) != nil {
		return "", false
	}
	h, ok := normalizeTopologyHost(u.Hostname())
	if !ok || !strings.Contains(h, ".") || net.ParseIP(h) != nil {
		return "", false
	}
	// Any numeric label (decimal, hex or octal) is an IP shorthand; four in a row
	// is a wildcard-DNS name such as 1.2.3.4.nip.io.
	run := 0
	for _, l := range strings.Split(h, ".") {
		if _, err := strconv.ParseUint(l, 0, 32); err == nil {
			return "", false
		}
		if isDigits(l) {
			run++
		} else {
			run = 0
		}
		if run >= 4 {
			return "", false
		}
	}
	for _, suf := range topologyPrivateSuffixes {
		if strings.HasSuffix(h, suf) {
			return "", false
		}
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
			if d, ok := normalizeTopologyHost(n.Label); ok {
				own[d] = true
			}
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

// externalEnvSources keeps only env values a read surface would show this
// caller: masked keys never become hosts, an unreadable settings row hides
// that app, and a restricted agent sees no production app env.
func (rt *Router) externalEnvSources(r *http.Request, services []store.DesiredService) []store.DesiredService {
	settings, settingsOK := rt.appOverridesForList(r.Context())
	if !settingsOK {
		return nil
	}
	_, restricted := rt.restrictedAgent(r)
	var kinds map[string]string
	if restricted {
		apps := make([]appListResource, len(services))
		for i, s := range services {
			apps[i].Name = s.Name
		}
		k, err := rt.agentAppEnvironmentKinds(r.Context(), apps)
		if err != nil {
			return nil
		}
		kinds = k
	}
	out := make([]store.DesiredService, 0, len(services))
	for _, s := range services {
		if restricted {
			if kind, ok := kinds[s.Name]; !ok || kind == agentProductionEnvKind {
				continue
			}
		}
		overrides := settings[s.Name].SensitiveOverrides
		env := make(map[string]string, len(s.Env))
		for k, v := range s.Env {
			if _, m := envredact.Value(k, v, overrides); !m.ValueRedacted {
				env[k] = v
			}
		}
		out = append(out, store.DesiredService{Name: s.Name, Env: env})
	}
	return out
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
		portMax := topologyFirewallPortMax()
		hostCount, ports := rt.firewallSummary(r.Context(), portMax)
		edgeCount := 0
		if rt.edgeFW.store != nil {
			if c, err := rt.edgeFW.store.CountEdgeFirewallRules(r.Context()); err == nil {
				edgeCount = c
			}
		}
		addFirewallNode(g, hostCount, ports, edgeCount, portMax)
	}
	addExternalNodes(g, rt.externalEnvSources(r, services), topologyEnvScanMax(), topologyExternalMax())
}

func isDigits(l string) bool {
	if l == "" {
		return false
	}
	for _, c := range l {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
