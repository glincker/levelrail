package adapt

import (
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/placement"
)

// PlaceRequest converts scheduler candidates and a request to the contract form.
func PlaceRequest(cands []placement.Candidate, req placement.Request) api.PlaceRequest {
	// ref: 03ac93f9029c
	out := api.PlaceRequest{Candidates: make([]api.Candidate, 0, len(cands))}
	for _, c := range cands {
		ac := api.Candidate{NodeID: c.ID, Labels: c.Labels, Name: c.Name, Schedulable: c.Schedulable, Online: c.Online, RelayOnly: c.RelayOnly,
			Load: c.Load, Capacity: capToAPI(c.Capacity), Requested: resToAPI(c.Requested), Workloads: c.Workloads}
		for _, t := range c.Taints {
			ac.Taints = append(ac.Taints, api.PlaceTaint{Key: t.Key, Value: t.Value, Effect: string(t.Effect)})
		}
		out.Candidates = append(out.Candidates, ac)
	}
	d := &api.PlaceDetail{Selector: req.Selector, Exclude: req.Exclude, Prefer: req.Prefer, Needs: resToAPI(req.Needs), Peers: req.Peers,
		Policy: api.PlacePolicy{CPUOvercommitPercent: req.Policy.CPUOvercommitPercent, MemoryOvercommitPercent: req.Policy.MemoryOvercommitPercent,
			MinFreeDiskPercent: req.Policy.MinFreeDiskPercent, RejectUnknown: req.Policy.RejectUnknown, ScoreMode: req.Policy.ScoreMode}}
	for _, t := range req.Tolerations {
		d.Tolerations = append(d.Tolerations, api.PlaceToleration{Key: t.Key, Operator: t.Operator, Value: t.Value, Effect: string(t.Effect)})
	}
	a := req.Affinity
	d.Affinity.NodeRequired = termsToAPI(a.NodeRequired)
	for _, w := range a.NodePreferred {
		d.Affinity.NodePreferred = append(d.Affinity.NodePreferred, api.PlaceWeightedTerm{Weight: w.Weight, Term: termToAPI(w.Term)})
	}
	for _, w := range a.Together {
		d.Affinity.Together = append(d.Affinity.Together, api.PlaceWorkloadTerm{Match: termsToAPI(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	for _, w := range a.Apart {
		d.Affinity.Apart = append(d.Affinity.Apart, api.PlaceWorkloadTerm{Match: termsToAPI(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	out.Detail = d
	return out
}

// PlaceRequestToDomain is the inverse of PlaceRequest; a request without detail yields an empty scheduler request.
func PlaceRequestToDomain(r api.PlaceRequest) ([]placement.Candidate, placement.Request) {
	cands := make([]placement.Candidate, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		pc := placement.Candidate{ID: c.NodeID, Name: c.Name, Labels: c.Labels, Schedulable: c.Schedulable, Online: c.Online, RelayOnly: c.RelayOnly,
			Load: c.Load, Capacity: capToDomain(c.Capacity), Requested: resToDomain(c.Requested), Workloads: c.Workloads}
		for _, t := range c.Taints {
			pc.Taints = append(pc.Taints, placement.Taint{Key: t.Key, Value: t.Value, Effect: placement.TaintEffect(t.Effect)})
		}
		cands = append(cands, pc)
	}
	var req placement.Request
	d := r.Detail
	if d == nil {
		return cands, req
	}
	req = placement.Request{Selector: d.Selector, Exclude: d.Exclude, Prefer: d.Prefer, Needs: resToDomain(d.Needs), Peers: d.Peers,
		Policy: placement.Policy{CPUOvercommitPercent: d.Policy.CPUOvercommitPercent, MemoryOvercommitPercent: d.Policy.MemoryOvercommitPercent,
			MinFreeDiskPercent: d.Policy.MinFreeDiskPercent, RejectUnknown: d.Policy.RejectUnknown, ScoreMode: d.Policy.ScoreMode}}
	for _, t := range d.Tolerations {
		req.Tolerations = append(req.Tolerations, placement.Toleration{Key: t.Key, Operator: t.Operator, Value: t.Value, Effect: placement.TaintEffect(t.Effect)})
	}
	req.Affinity.NodeRequired = termsToDomain(d.Affinity.NodeRequired)
	for _, w := range d.Affinity.NodePreferred {
		req.Affinity.NodePreferred = append(req.Affinity.NodePreferred, placement.WeightedNodeTerm{Weight: w.Weight, Term: termToDomain(w.Term)})
	}
	for _, w := range d.Affinity.Together {
		req.Affinity.Together = append(req.Affinity.Together, placement.WorkloadTerm{Match: termsToDomain(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	for _, w := range d.Affinity.Apart {
		req.Affinity.Apart = append(req.Affinity.Apart, placement.WorkloadTerm{Match: termsToDomain(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	return cands, req
}

// EvaluationFromDomain converts one scheduler evaluation to the contract form.
func EvaluationFromDomain(e placement.Evaluation) api.Evaluation {
	return api.Evaluation{NodeID: e.NodeID, Eligible: e.Eligible, Reason: e.Reason, CapacityBlocked: e.Capacity}
}

func capToAPI(c placement.Capacity) api.PlaceCapacity {
	return api.PlaceCapacity{CPUMilli: amtToAPI(c.CPUMilli), MemoryBytes: amtToAPI(c.MemoryBytes), DiskTotalBytes: amtToAPI(c.DiskTotalBytes), DiskFreeBytes: amtToAPI(c.DiskFreeBytes)}
}

func capToDomain(c api.PlaceCapacity) placement.Capacity {
	return placement.Capacity{CPUMilli: amtToDomain(c.CPUMilli), MemoryBytes: amtToDomain(c.MemoryBytes), DiskTotalBytes: amtToDomain(c.DiskTotalBytes), DiskFreeBytes: amtToDomain(c.DiskFreeBytes)}
}

func amtToAPI(a placement.Amount) api.PlaceAmount {
	return api.PlaceAmount{Value: a.Value, Known: a.Known}
}
func amtToDomain(a api.PlaceAmount) placement.Amount {
	return placement.Amount{Value: a.Value, Known: a.Known}
}

func resToAPI(r placement.Resources) api.PlaceResources {
	return api.PlaceResources{CPUMilli: r.CPUMilli, MemoryBytes: r.MemoryBytes, DiskBytes: r.DiskBytes}
}

func resToDomain(r api.PlaceResources) placement.Resources {
	return placement.Resources{CPUMilli: r.CPUMilli, MemoryBytes: r.MemoryBytes, DiskBytes: r.DiskBytes}
}

func termToAPI(t placement.LabelTerm) api.PlaceTerm {
	return api.PlaceTerm{Key: t.Key, Op: string(t.Op), Values: t.Values}
}

func termToDomain(t api.PlaceTerm) placement.LabelTerm {
	return placement.LabelTerm{Key: t.Key, Op: placement.MatchOp(t.Op), Values: t.Values}
}

func termsToAPI(in []placement.LabelTerm) []api.PlaceTerm {
	var out []api.PlaceTerm
	for _, t := range in {
		out = append(out, termToAPI(t))
	}
	return out
}

func termsToDomain(in []api.PlaceTerm) []placement.LabelTerm {
	var out []placement.LabelTerm
	for _, t := range in {
		out = append(out, termToDomain(t))
	}
	return out
}
