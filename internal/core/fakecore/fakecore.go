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

func (engine) JudgeNode(_ context.Context, f api.NodeFacts) (api.NodeVerdict, error) {
	return api.NodeVerdict{Phase: f.Phase}, nil
}

func (engine) PlanEvacuation(_ context.Context, r api.EvacRequest) (api.EvacPlan, error) {
	var steps []api.EvacStep
	for _, x := range r.Resources {
		steps = append(steps, api.EvacStep{Kind: x.Kind, Name: x.Name, Class: "decision", Reason: "fake"})
	}
	return api.EvacPlan{Steps: steps}, nil
}

func (e engine) PlanDrain(ctx context.Context, r api.DrainRequest) (api.DrainPlan, error) {
	out := api.DrainPlan{Order: append([]string(nil), r.Resources...)}
	for _, it := range r.Items {
		pick, _ := e.Spread(ctx, it.Place)
		out.Steps = append(out.Steps, api.DrainStep{Kind: it.Kind, Name: it.Name, Target: pick.NodeID, Blocked: pick.NodeID == "", Reason: pick.Refusal, Pick: pick})
	}
	return out, nil
}

func (e engine) PickTarget(ctx context.Context, r api.TargetRequest) (api.Target, error) {
	pick, _ := e.Spread(ctx, r.Place)
	return api.Target{NodeID: pick.NodeID, Blocked: pick.NodeID == "", Reason: pick.Refusal, Pick: pick}, nil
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
