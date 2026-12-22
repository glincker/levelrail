package adapt

import (
	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/placement"
)

// PlaceRequest converts scheduler candidates and a request to the contract form.
func PlaceRequest(cands []placement.Candidate, req placement.Request) api.PlaceRequest {
	// ref: 03ac93f9029c
	regionWeight, providerWeight := spreadWeight(EnvRegionSpreadWeight), spreadWeight(EnvProviderSpreadWeight)
	out := api.PlaceRequest{Candidates: make([]api.Candidate, 0, len(cands)), Selector: req.Selector, Exclude: req.Exclude, Prefer: req.Prefer, ImageArchs: req.ImageArchs,
		Needs: resToAPI(req.Needs), Peers: req.Peers,
		Policy: api.PlacePolicy{CPUOvercommitPercent: req.Policy.CPUOvercommitPercent, MemoryOvercommitPercent: req.Policy.MemoryOvercommitPercent,
			MinFreeDiskPercent: req.Policy.MinFreeDiskPercent, RejectUnknown: req.Policy.RejectUnknown, ScoreMode: req.Policy.ScoreMode,
			RegionSpreadWeight: &regionWeight, ProviderSpreadWeight: &providerWeight}}
	for _, c := range cands {
		ac := api.Candidate{NodeID: c.ID, Labels: c.Labels, Name: c.Name, Schedulable: c.Schedulable, Online: c.Online, RelayOnly: c.RelayOnly,
			Load: c.Load, Capacity: capToAPI(c.Capacity), Requested: resToAPI(c.Requested), Unreachable: c.Unreachable, Arch: c.Arch}
		for _, w := range c.Workloads {
			ac.Workloads = append(ac.Workloads, api.LabelSet{Labels: w})
		}
		for _, t := range c.Taints {
			ac.Taints = append(ac.Taints, api.PlaceTaint{Key: t.Key, Value: t.Value, Effect: string(t.Effect)})
		}
		out.Candidates = append(out.Candidates, ac)
	}
	for _, t := range req.Tolerations {
		out.Tolerations = append(out.Tolerations, api.PlaceToleration{Key: t.Key, Operator: t.Operator, Value: t.Value, Effect: string(t.Effect)})
	}
	a := req.Affinity
	out.Affinity.NodeRequired = termsToAPI(a.NodeRequired)
	for _, w := range a.NodePreferred {
		out.Affinity.NodePreferred = append(out.Affinity.NodePreferred, api.PlaceWeightedTerm{Weight: w.Weight, Term: termToAPI(w.Term)})
	}
	for _, w := range a.Together {
		out.Affinity.Together = append(out.Affinity.Together, api.PlaceWorkloadTerm{Match: termsToAPI(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	for _, w := range a.Apart {
		out.Affinity.Apart = append(out.Affinity.Apart, api.PlaceWorkloadTerm{Match: termsToAPI(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	return out
}

// PlaceRequestToDomain is the inverse of PlaceRequest.
func PlaceRequestToDomain(r api.PlaceRequest) ([]placement.Candidate, placement.Request) {
	cands := make([]placement.Candidate, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		pc := placement.Candidate{ID: c.NodeID, Name: c.Name, Labels: c.Labels, Schedulable: c.Schedulable, Online: c.Online, RelayOnly: c.RelayOnly,
			Load: c.Load, Capacity: capToDomain(c.Capacity), Requested: resToDomain(c.Requested), Unreachable: c.Unreachable, Arch: c.Arch}
		for _, w := range c.Workloads {
			pc.Workloads = append(pc.Workloads, w.Labels)
		}
		for _, t := range c.Taints {
			pc.Taints = append(pc.Taints, placement.Taint{Key: t.Key, Value: t.Value, Effect: placement.TaintEffect(t.Effect)})
		}
		cands = append(cands, pc)
	}
	req := placement.Request{Selector: r.Selector, Exclude: r.Exclude, Prefer: r.Prefer, Needs: resToDomain(r.Needs), Peers: r.Peers, ImageArchs: r.ImageArchs,
		Policy: placement.Policy{CPUOvercommitPercent: r.Policy.CPUOvercommitPercent, MemoryOvercommitPercent: r.Policy.MemoryOvercommitPercent,
			MinFreeDiskPercent: r.Policy.MinFreeDiskPercent, RejectUnknown: r.Policy.RejectUnknown, ScoreMode: r.Policy.ScoreMode}}
	for _, t := range r.Tolerations {
		req.Tolerations = append(req.Tolerations, placement.Toleration{Key: t.Key, Operator: t.Operator, Value: t.Value, Effect: placement.TaintEffect(t.Effect)})
	}
	req.Affinity.NodeRequired = termsToDomain(r.Affinity.NodeRequired)
	for _, w := range r.Affinity.NodePreferred {
		req.Affinity.NodePreferred = append(req.Affinity.NodePreferred, placement.WeightedNodeTerm{Weight: w.Weight, Term: termToDomain(w.Term)})
	}
	for _, w := range r.Affinity.Together {
		req.Affinity.Together = append(req.Affinity.Together, placement.WorkloadTerm{Match: termsToDomain(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	for _, w := range r.Affinity.Apart {
		req.Affinity.Apart = append(req.Affinity.Apart, placement.WorkloadTerm{Match: termsToDomain(w.Match), Topology: w.Topology, Weight: w.Weight})
	}
	return cands, req
}

// EvaluationFromDomain converts one scheduler evaluation to the contract form.
func EvaluationFromDomain(e placement.Evaluation) api.Evaluation {
	out := api.Evaluation{NodeID: e.NodeID, Name: e.Name, Zone: e.Zone, Region: e.Region, Provider: e.Provider, Eligible: e.Eligible, Reason: e.Reason,
		CapacityBlocked: e.Capacity, Unverified: e.Unverified, Load: e.Load, SoftTaints: e.SoftTaints, AffinityScore: e.AffinityScore}
	if e.Headroom != nil {
		out.HeadroomKnown, out.HeadroomPermille = true, *e.Headroom
	}
	for _, d := range e.Dimensions {
		pd := api.PlaceDimension{Name: d.Name, Requested: d.Requested, Need: d.Need, Shortfall: d.Shortfall}
		if d.Allocatable != nil {
			pd.Allocatable = api.PlaceAmount{Value: *d.Allocatable, Known: true}
		}
		if d.Free != nil {
			pd.Free = api.PlaceAmount{Value: *d.Free, Known: true}
		}
		out.Dimensions = append(out.Dimensions, pd)
	}
	return out
}

// EvaluationToDomain is the inverse of EvaluationFromDomain.
func EvaluationToDomain(e api.Evaluation) placement.Evaluation {
	out := placement.Evaluation{NodeID: e.NodeID, Name: e.Name, Zone: e.Zone, Region: e.Region, Provider: e.Provider, Eligible: e.Eligible, Reason: e.Reason,
		Capacity: e.CapacityBlocked, Unverified: e.Unverified, Load: e.Load, SoftTaints: e.SoftTaints, AffinityScore: e.AffinityScore,
		Dimensions: []placement.Dimension{}}
	if e.HeadroomKnown {
		h := e.HeadroomPermille
		out.Headroom = &h
	}
	for _, d := range e.Dimensions {
		pd := placement.Dimension{Name: d.Name, Requested: d.Requested, Need: d.Need, Shortfall: d.Shortfall}
		if d.Allocatable.Known {
			v := d.Allocatable.Value
			pd.Allocatable = &v
		}
		if d.Free.Known {
			v := d.Free.Value
			pd.Free = &v
		}
		out.Dimensions = append(out.Dimensions, pd)
	}
	return out
}

// PickFromDecision converts a scheduler decision to the contract form.
func PickFromDecision(d placement.Decision, refusal string) api.Pick {
	out := api.Pick{NodeID: d.NodeID, Why: d.Why, Refusal: refusal, Warnings: d.Warnings}
	for _, e := range d.Considered {
		out.Considered = append(out.Considered, EvaluationFromDomain(e))
	}
	return out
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
