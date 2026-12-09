package adapt

import (
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/nodescale"
	"github.com/glincker/levelrail/internal/placement"
)

// ScaleInRequestToAPI converts a scale-in selection to the contract form.
func ScaleInRequestToAPI(in nodescale.Selection) api.ScaleInRequest {
	// ref: 0fe0328e1c1c
	out := api.ScaleInRequest{IdleThresholdMin: in.IdleMinutes, Facts: make([]api.ScaleInNode, 0, len(in.Facts))}
	for _, f := range in.Facts {
		n := f.Node
		out.Facts = append(out.Facts, api.ScaleInNode{ID: n.ID, Name: n.Name, Pools: n.Pools, IdleMin: f.IdleMinutes, Busy: f.Busy,
			Provisioned: n.Provisioned, ControlPlane: n.ControlPlane, HoldsVolumes: n.HoldsVolumes,
			AutoscaleOn: n.Labels[nodescale.LabelAutoscale] == nodescale.LabelAutoscaleOn, MonthlyPrice: n.MonthlyPrice})
	}
	return out
}

// ScaleInRequestToDomain is the inverse of ScaleInRequestToAPI.
func ScaleInRequestToDomain(r api.ScaleInRequest) nodescale.Selection {
	out := nodescale.Selection{IdleMinutes: r.IdleThresholdMin, Facts: make([]nodescale.Fact, 0, len(r.Facts))}
	for _, x := range r.Facts {
		n := nodescale.Node{ID: x.ID, Name: x.Name, Pools: x.Pools, Provisioned: x.Provisioned, ControlPlane: x.ControlPlane,
			HoldsVolumes: x.HoldsVolumes, MonthlyPrice: x.MonthlyPrice}
		if x.AutoscaleOn {
			n.Labels = map[string]string{nodescale.LabelAutoscale: nodescale.LabelAutoscaleOn}
		}
		out.Facts = append(out.Facts, nodescale.Fact{Node: n, IdleMinutes: x.IdleMin, Busy: x.Busy})
	}
	return out
}

// ScaleInPlanToAPI converts selector choices to the contract form.
func ScaleInPlanToAPI(cs []nodescale.Choice) api.ScaleInPlan {
	out := api.ScaleInPlan{Candidates: make([]api.ScaleInCandidate, 0, len(cs))}
	for _, c := range cs {
		out.Candidates = append(out.Candidates, api.ScaleInCandidate{NodeID: c.NodeID, Pool: c.Pool, Reason: c.Reason})
	}
	return out
}

// ScaleInPlanToDomain is the inverse of ScaleInPlanToAPI.
func ScaleInPlanToDomain(p api.ScaleInPlan) []nodescale.Choice {
	out := make([]nodescale.Choice, 0, len(p.Candidates))
	for _, c := range p.Candidates {
		out = append(out, nodescale.Choice{NodeID: c.NodeID, Pool: c.Pool, Reason: c.Reason})
	}
	return out
}

// TargetRequest converts one resource's placement input to the contract form.
func TargetRequest(kind, name, from string, cands []placement.Candidate, req placement.Request, dbNodes []string) api.TargetRequest {
	return api.TargetRequest{Kind: kind, Name: name, From: from, Place: PlaceRequest(cands, req), DatabaseNodes: dbNodes}
}

// DrainItem converts one drain resource to the contract form.
func DrainItem(kind, name string, cands []placement.Candidate, req placement.Request) api.DrainItem {
	return api.DrainItem{Kind: kind, Name: name, Place: PlaceRequest(cands, req)}
}
