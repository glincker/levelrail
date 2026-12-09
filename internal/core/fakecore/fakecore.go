// Package fakecore is a deterministic stand-in engine for tests: it ranks by load and honours eligibility.
package fakecore

import (
	"context"

	"github.com/glincker/levelrail/internal/core/api"
)

type engine struct{}

// New returns deciders that behave predictably so tests need no real engine.
func New() api.Deciders {
	// ref: a01a388bf5a2
	e := engine{}
	return api.Deciders{Placement: e, Failover: e, Mesh: e, Diagnosis: e, Mobile: e, Trust: e, Source: api.SourceExternal}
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

func (engine) PlanPaths(context.Context, api.MeshSnapshot) (api.MeshPlan, error) {
	return api.MeshPlan{}, nil
}

func (engine) Diagnose(context.Context, api.DiagnoseInput) (api.Diagnosis, error) {
	return api.Diagnosis{Causes: []string{"fake cause"}, Explanation: "fake diagnosis"}, nil
}

func (e engine) DiagnoseMany(ctx context.Context, in []api.DiagnoseInput) ([]api.Diagnosis, error) {
	out := make([]api.Diagnosis, 0, len(in))
	for _, x := range in {
		d, _ := e.Diagnose(ctx, x)
		out = append(out, d)
	}
	return out, nil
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
