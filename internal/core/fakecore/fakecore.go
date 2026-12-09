// Package fakecore is a deterministic stand-in engine for tests: it ranks by free space and accepts everything.
package fakecore

import (
	"context"
	"sort"

	"github.com/glincker/levelrail/internal/core/api"
)

type engine struct{}

// New returns deciders that behave predictably so tests need no real engine.
func New() api.Deciders {
	// ref: a01a388bf5a2
	e := engine{}
	return api.Deciders{Placement: e, Failover: e, Mesh: e, Diagnosis: e, Mobile: e, Trust: e, Source: api.SourceOfficial}
}

func (engine) Rank(_ context.Context, r api.PlaceRequest) (api.PlaceResult, error) {
	out := make([]api.Evaluation, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		out = append(out, api.Evaluation{NodeID: c.NodeID, Eligible: c.FreeMB >= r.NeedMB, Score: float64(c.FreeMB), Reasons: []string{"fake"}})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return api.PlaceResult{Evaluations: out}, nil
}

func (e engine) Simulate(ctx context.Context, r api.SimRequest) (api.SimResult, error) {
	res, err := e.Rank(ctx, r.Place)
	return api.SimResult{Result: res}, err
}

func (engine) JudgeNode(_ context.Context, s api.NodeSnapshot) (api.NodeVerdict, error) {
	return api.NodeVerdict{NextState: "ok", Healthy: s.Healthy}, nil
}

func (engine) PlanEvacuation(_ context.Context, r api.EvacRequest) (api.EvacPlan, error) {
	var steps []api.EvacStep
	for _, id := range r.Node.Resources {
		if len(r.Candidates) > 0 {
			steps = append(steps, api.EvacStep{ResourceID: id, TargetNode: r.Candidates[0].NodeID, Fence: true})
		}
	}
	return api.EvacPlan{Steps: steps}, nil
}

func (engine) PlanDrain(_ context.Context, r api.DrainRequest) (api.DrainPlan, error) {
	return api.DrainPlan{Order: append([]string(nil), r.Resources...)}, nil
}

func (engine) PlanScaleIn(context.Context, api.ScaleInRequest) (api.ScaleInPlan, error) {
	return api.ScaleInPlan{}, nil
}

func (engine) JudgeCapacity(_ context.Context, _ api.CapacityRequest) (api.CapacityVerdict, error) {
	return api.CapacityVerdict{Band: "ok"}, nil
}

func (engine) PlanPaths(context.Context, api.MeshSnapshot) (api.MeshPlan, error) {
	return api.MeshPlan{}, nil
}

func (engine) Diagnose(_ context.Context, in api.DiagnoseInput) (api.Diagnosis, error) {
	return api.Diagnosis{Code: in.ErrorCode, Summary: "fake diagnosis", Causes: []string{"fake cause"}}, nil
}

func (engine) ProposeFixes(context.Context, api.DiagnoseInput) ([]api.FixProposal, error) {
	return []api.FixProposal{{ID: "fake", Title: "fake fix"}}, nil
}

func (engine) DecidePairing(_ context.Context, r api.PairRequest) (api.PairDecision, error) {
	return api.PairDecision{Allowed: true, Abilities: r.Abilities, TTLSecs: 3600}, nil
}

func (engine) DecideSession(context.Context, api.SessionFacts) (api.SessionDecision, error) {
	return api.SessionDecision{Refresh: true}, nil
}

func (engine) Decide(context.Context, api.EnrollFacts) (api.TrustVerdict, error) {
	return api.TrustVerdict{Outcome: api.TrustAccept, Reason: "fake"}, nil
}
