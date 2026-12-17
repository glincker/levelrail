package api

import (
	"net/http"
	"strings"
)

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
}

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
		if c, ok := byHost[strings.ToLower(n.Label)]; ok {
			days := c.DaysLeft
			facts.CertSource, facts.CertStatus, facts.DaysLeft = certSourceFact(c), c.Status, &days
			worst = worseCertStatus(worst, c.Status)
			if !haveDays || days < minDays {
				minDays, haveDays = days, true
			}
		}
		if dnsCounts != nil {
			count := dnsCounts[strings.ToLower(n.Label)]
			ok := count > 0
			facts.DNSOK, facts.DNSRecords = &ok, &count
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
func (rt *Router) topologyFactSources(r *http.Request, g topologyGraph) ([]certificateStatus, map[string]int) {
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
	counts := map[string]int{}
	for _, n := range g.Nodes {
		if n.Kind != TopologyKindDomain {
			continue
		}
		rows, err := ms.ListManagedDNSRecords(r.Context(), n.Label)
		if err != nil {
			continue
		}
		counts[strings.ToLower(n.Label)] = len(rows)
	}
	return certs, counts
}
