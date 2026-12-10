package placement

import "sort"

// Well-known node label keys that name a failure domain.
const (
	LabelRegion   = "region"
	LabelZone     = "zone"
	LabelProvider = "provider"
)

// ZoneOf returns the node's failure domain: its zone label, or "" when unlabeled.
func ZoneOf(labels map[string]string) string { return labels[LabelZone] }

// applyZones stamps each evaluation with its zone and region.
func applyZones(cands []Candidate, evals []Evaluation) {
	byID := make(map[string]map[string]string, len(cands))
	for _, c := range cands {
		byID[c.ID] = c.Labels
	}
	for i := range evals {
		evals[i].Zone = ZoneOf(byID[evals[i].NodeID])
		evals[i].Region = byID[evals[i].NodeID][LabelRegion]
		evals[i].Provider = byID[evals[i].NodeID][LabelProvider]
	}
}

// ZoneSummary is one failure domain with the workloads it carries.
type ZoneSummary struct {
	Zone      string   `json:"zone"`
	Region    string   `json:"region,omitempty"`
	Providers []string `json:"providers,omitempty"`
	NodeIDs   []string `json:"node_ids"`
	Online    int      `json:"online_nodes"`
	Workloads int      `json:"workloads"`
}

// Zones groups candidates by zone (unlabeled nodes share the "" zone).
func Zones(cands []Candidate) []ZoneSummary {
	idx := map[string]*ZoneSummary{}
	provs := map[string]map[string]bool{}
	var order []string
	for _, c := range cands {
		zone := ZoneOf(c.Labels)
		s, ok := idx[zone]
		if !ok {
			s = &ZoneSummary{Zone: zone, NodeIDs: []string{}}
			idx[zone] = s
			provs[zone] = map[string]bool{}
			order = append(order, zone)
		}
		if s.Region == "" {
			s.Region = c.Labels[LabelRegion]
		}
		if p := c.Labels[LabelProvider]; p != "" {
			provs[zone][p] = true
		}
		s.NodeIDs = append(s.NodeIDs, c.ID)
		s.Workloads += c.Load
		if c.Online {
			s.Online++
		}
	}
	sort.Strings(order)
	out := make([]ZoneSummary, 0, len(order))
	for _, zone := range order {
		s := idx[zone]
		for p := range provs[zone] {
			s.Providers = append(s.Providers, p)
		}
		sort.Strings(s.Providers)
		sort.Strings(s.NodeIDs)
		out = append(out, *s)
	}
	return out
}
