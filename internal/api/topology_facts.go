package api

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
)

// defaultTopologyDNSLookupMax bounds per-request DNS reads, one query per
// domain node; the env var lets an operator widen it without a rebuild.
const defaultTopologyDNSLookupMax = 100

func topologyDNSLookupMax() int {
	if v, err := strconv.Atoi(os.Getenv("LEVELRAIL_TOPOLOGY_DNS_LOOKUP_MAX")); err == nil && v > 0 {
		return v
	}
	return defaultTopologyDNSLookupMax
}

// TopologyKindIngress is the proxy box that fronts every domain node.
const TopologyKindIngress = "ingress"

const ingressNodeID = "ingress:proxy"

// topologyFacts are literal stored values for a node, never a verdict. A
// nil pointer means the store holds nothing for that fact.
type topologyFacts struct {
	State      string `json:"state,omitempty"`
	CertSource string `json:"cert_source,omitempty"`
	CertStatus string `json:"cert_status,omitempty"`
	DaysLeft   *int   `json:"days_left,omitempty"`
	DNSOK      *bool  `json:"dns_ok,omitempty"`
	DNSRecords *int   `json:"dns_records,omitempty"`
	// Cron and pipeline nodes: literal stored schedule and last run values.
	Schedule   string     `json:"schedule,omitempty"`
	LastResult string     `json:"last_result,omitempty"`
	LastRunAt  *time.Time `json:"last_run_at,omitempty"`
	NextRunAt  *time.Time `json:"next_run_at,omitempty"`
	Branch     string     `json:"branch,omitempty"`
	// Boundary nodes: links to domains or apps, stored rule count, allowed ports.
	LinkCount *int   `json:"link_count,omitempty"`
	RuleCount *int   `json:"rule_count,omitempty"`
	OpenPorts string `json:"open_ports,omitempty"`
	// App nodes: repository name of the image only, for the brand logo.
	Image string `json:"image,omitempty"`
	// Icon is the logo the user picked, which wins over the image name.
	Icon string `json:"icon,omitempty"`
	// App nodes: whether a succeeded deploy exists, its time, desired replicas.
	Deployed        *bool      `json:"deployed,omitempty"`
	LastDeployAt    *time.Time `json:"last_deploy_at,omitempty"`
	ReplicasDesired *int       `json:"replicas_desired,omitempty"`
	// Domain nodes: public CA name, wildcard coverage and how many visible
	// domains share the certificate. The certificate itself never leaves.
	CertIssuer      string `json:"cert_issuer,omitempty"`
	CertWildcard    *bool  `json:"cert_wildcard,omitempty"`
	CertSharedCount *int   `json:"cert_shared_count,omitempty"`
}

// imageBrandName reduces an image reference to its last repository segment
// ("ghcr.io/acme/redis:7@sha256:..." becomes "redis"): no registry host,
// credentials, tag or digest ever reach the wire.
func imageBrandName(ref string) string {
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		ref = ref[i+1:]
	}
	// Only a real digest may follow "@"; anything else is credentials, so no name.
	if i := strings.Index(ref, "@"); i >= 0 {
		d := ref[i+1:]
		if !strings.HasPrefix(d, "sha256:") && !strings.HasPrefix(d, "sha512:") {
			return ""
		}
		ref = ref[:i]
	}
	if i := strings.Index(ref, ":"); i >= 0 {
		ref = ref[:i]
	}
	ref = strings.ToLower(strings.TrimSpace(ref))
	// A malformed reference can leave credential fragments; only a plain name may leave.
	if len(ref) > 128 || !imageBrandNameRe.MatchString(ref) {
		return ""
	}
	return ref
}

var imageBrandNameRe = lazyre.New(`^[a-z0-9]+([._-][a-z0-9]+)*$`)

// certSourceFact names who issued the certificate in the words the canvas
// shows: own (uploaded), acme or internal.
func certSourceFact(c certificateStatus) string {
	// ref: 3f3e0117fc5d
	switch c.TLSOwner {
	case "custom":
		return "own"
	case "acme", "internal", "proxy":
		return c.TLSOwner
	}
	if c.Source == "custom" {
		return "own"
	}
	return c.Source
}

// applyTopologyFacts adds an ingress node over the domain nodes and fills
// facts from certificates and DNS records the caller can already read.
// dnsCounts is nil when no DNS tracking exists, so no dns fact is invented.
func applyTopologyFacts(g *topologyGraph, certs []certificateStatus, dnsCounts map[string]int) {
	byHost := map[string]certificateStatus{}
	for _, c := range certs {
		byHost[strings.ToLower(c.Domain)] = c
		for _, san := range c.SANs {
			if _, ok := byHost[strings.ToLower(san)]; !ok {
				byHost[strings.ToLower(san)] = c
			}
		}
	}

	// shared counts visible domains per certificate, keyed by its primary
	// subject so the count never needs the certificate id.
	shared := map[string]int{}
	certFor := func(host string) (certificateStatus, bool) {
		if c, ok := byHost[host]; ok {
			return c, true
		}
		w := wildcardHost(host)
		if w == "" {
			return certificateStatus{}, false
		}
		c, ok := byHost[w]
		return c, ok
	}
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindDomain {
			if c, ok := certFor(strings.ToLower(n.Label)); ok {
				shared[strings.ToLower(c.Domain)]++
			}
		}
	}

	worst := ""
	minDays := 0
	haveDays := false
	var domains []string
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.Kind != TopologyKindDomain {
			continue
		}
		domains = append(domains, n.ID)
		facts := topologyFacts{}
		if c, ok := certFor(strings.ToLower(n.Label)); ok {
			days := c.DaysLeft
			facts.CertSource, facts.CertStatus, facts.DaysLeft = certSourceFact(c), c.Status, &days
			wild, count := certWildcard(c), shared[strings.ToLower(c.Domain)]
			facts.CertIssuer, facts.CertWildcard, facts.CertSharedCount = certIssuerFact(c.Kind), &wild, &count
			worst = worseCertStatus(worst, c.Status)
			if !haveDays || days < minDays {
				minDays, haveDays = days, true
			}
		}
		if dnsCounts != nil {
			// Absent means not looked up (over the cap), so no fact is shown.
			if count, found := dnsCounts[strings.ToLower(n.Label)]; found {
				ok := count > 0
				facts.DNSOK, facts.DNSRecords = &ok, &count
			}
		}
		if facts != (topologyFacts{}) {
			n.Facts = &facts
		}
	}
	if len(domains) == 0 {
		return
	}

	state := worst
	if state == "" {
		state = "no_certificate"
	}
	ingress := topologyFacts{State: state}
	if haveDays {
		ingress.DaysLeft = &minDays
	}
	g.Nodes = append(g.Nodes, topologyNode{ID: ingressNodeID, Kind: TopologyKindIngress, Label: "ingress", Facts: &ingress})
	for _, d := range domains {
		g.Edges = append(g.Edges, topologyEdge{From: ingressNodeID, To: d, Kind: TopologyEdgeRouting})
	}
	sortTopologyGraph(g)
}

// worseCertStatus keeps the most urgent literal status seen so far.
func worseCertStatus(cur, next string) string {
	rank := map[string]int{"": 0, "healthy": 1, "expiring_soon": 2, "expired": 3}
	if rank[next] > rank[cur] {
		return next
	}
	return cur
}

// topologyFactSources reads certificates and DNS counts for the graph's
// domains. Certificates are already filtered to what the caller can read.
// A graph without domain nodes needs neither, so it does no store work.
func (rt *Router) topologyFactSources(r *http.Request, g topologyGraph) ([]certificateStatus, map[string]int) {
	var domains []string
	for _, n := range g.Nodes {
		if n.Kind == TopologyKindDomain {
			domains = append(domains, n.Label)
		}
	}
	if len(domains) == 0 {
		return nil, nil
	}
	var certs []certificateStatus
	if rt.certs != nil && rt.domainTLSCert != nil && rt.domains != nil {
		if c, err := rt.certificateStatuses(r); err == nil {
			certs = c
		}
	}
	ms := rt.managedDNS()
	if ms == nil {
		return certs, nil
	}
	return certs, topologyDNSCounts(r.Context(), ms, domains, topologyDNSLookupMax())
}

// topologyDNSCounts looks up at most limit domains, so one request cannot fan
// out into a query per domain on a large fleet.
func topologyDNSCounts(ctx context.Context, ms managedDNSStore, domains []string, limit int) map[string]int {
	counts := map[string]int{}
	if len(domains) > limit {
		domains = domains[:limit]
	}
	if b, ok := ms.(interface {
		CountManagedDNSRecords(ctx context.Context, domains []string) (map[string]int, error)
	}); ok {
		if byDomain, err := b.CountManagedDNSRecords(ctx, domains); err == nil {
			for d, n := range byDomain {
				counts[strings.ToLower(d)] = n
			}
			return counts
		}
	}
	for i, d := range domains {
		if i >= limit {
			break
		}
		rows, err := ms.ListManagedDNSRecords(ctx, d)
		if err != nil {
			continue
		}
		counts[strings.ToLower(d)] = len(rows)
	}
	return counts
}
