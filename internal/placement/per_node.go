package placement

import "sort"

// PlanPerNode returns the node ids that run a per-node workload, sorted. Every
// eligible node gets one replica. With onDrain "keep" a node already running the
// workload keeps it while only a cordon or a NoSchedule taint blocks it, like a
// DaemonSet pod that outlives a cordon; NoExecute, an offline node or a label
// mismatch always evicts.
func PlanPerNode(cands []Candidate, req Request, current []string, onDrain string) []string {
	fit, _ := EligibleSplit(cands, req)
	out := make([]string, 0, len(fit))
	have := map[string]bool{}
	for _, e := range fit {
		out = append(out, e.NodeID)
		have[e.NodeID] = true
	}
	if onDrain == "evict" {
		return out
	}
	req.aff = buildAffinityState(cands, req.Affinity)
	held := map[string]bool{}
	for _, id := range current {
		held[id] = true
	}
	for _, c := range cands {
		if !held[c.ID] || have[c.ID] {
			continue
		}
		relaxed := c
		relaxed.Schedulable = true
		relaxed.Taints = nil
		for _, t := range c.Taints {
			if t.Effect != EffectNoSchedule {
				relaxed.Taints = append(relaxed.Taints, t)
			}
		}
		if Evaluate(relaxed, req).Eligible {
			out = append(out, c.ID)
		}
	}
	sort.Strings(out)
	return out
}
