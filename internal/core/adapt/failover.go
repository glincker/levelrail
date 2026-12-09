package adapt

import (
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/nodefailure"
)

// FactsToAPI converts node failure facts to the contract form.
func FactsToAPI(f nodefailure.Facts) api.NodeFacts {
	// ref: da1687d6bd34
	return api.NodeFacts{NodeID: f.NodeID, OS: f.OS, SilentNanos: f.SilentNanos, Seen: f.Seen, Mode: f.Mode, GraceNanos: f.GraceNanos,
		Phase: f.Phase, HasState: f.HasState, RecoveringNanos: f.RecoveringNanos, RecoveryHoldNanos: f.RecoveryHoldNanos, AllFenced: f.AllFenced}
}

// FactsToDomain is the inverse of FactsToAPI.
func FactsToDomain(f api.NodeFacts) nodefailure.Facts {
	return nodefailure.Facts{NodeID: f.NodeID, OS: f.OS, SilentNanos: f.SilentNanos, Seen: f.Seen, Mode: f.Mode, GraceNanos: f.GraceNanos,
		Phase: f.Phase, HasState: f.HasState, RecoveringNanos: f.RecoveringNanos, RecoveryHoldNanos: f.RecoveryHoldNanos, AllFenced: f.AllFenced}
}

// VerdictToDomain converts a contract verdict to the server form.
func VerdictToDomain(v api.NodeVerdict) nodefailure.Verdict {
	return nodefailure.Verdict{Phase: v.Phase, Act: v.Act, Clear: v.Clear, Reason: v.Reason}
}

// VerdictToAPI is the inverse of VerdictToDomain.
func VerdictToAPI(v nodefailure.Verdict) api.NodeVerdict {
	return api.NodeVerdict{Phase: v.Phase, Act: v.Act, Clear: v.Clear, Reason: v.Reason}
}

// EvacRequestToAPI converts the resources of a failing node to the contract form.
func EvacRequestToAPI(nodeID string, rs []nodefailure.Resource) api.EvacRequest {
	out := api.EvacRequest{NodeID: nodeID, Resources: make([]api.EvacResource, 0, len(rs))}
	for _, r := range rs {
		out.Resources = append(out.Resources, api.EvacResource{Kind: r.Kind, Name: r.Name, Volumes: r.Volumes})
	}
	return out
}

// EvacRequestToDomain is the inverse of EvacRequestToAPI.
func EvacRequestToDomain(r api.EvacRequest) []nodefailure.Resource {
	out := make([]nodefailure.Resource, 0, len(r.Resources))
	for _, x := range r.Resources {
		out = append(out, nodefailure.Resource{Kind: x.Kind, Name: x.Name, Volumes: x.Volumes})
	}
	return out
}

// EvacPlanToDomain converts a contract plan to server steps.
func EvacPlanToDomain(p api.EvacPlan) []nodefailure.Step {
	out := make([]nodefailure.Step, 0, len(p.Steps))
	for _, s := range p.Steps {
		out = append(out, nodefailure.Step{Kind: s.Kind, Name: s.Name, Class: s.Class, Reason: s.Reason})
	}
	return out
}

// EvacPlanToAPI is the inverse of EvacPlanToDomain.
func EvacPlanToAPI(steps []nodefailure.Step) api.EvacPlan {
	out := api.EvacPlan{Steps: make([]api.EvacStep, 0, len(steps))}
	for _, s := range steps {
		out.Steps = append(out.Steps, api.EvacStep{Kind: s.Kind, Name: s.Name, Class: s.Class, Reason: s.Reason})
	}
	return out
}
