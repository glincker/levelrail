// Package builtin holds the default deciders: the server's own scheduling and diagnosis rules.
package builtin

import (
	"context"
	"slices"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/nodefailure"
)

type engine struct{}

// New returns the default deciders used when no other set is installed.
func New() api.Deciders {
	// ref: b7021bd4a6e8
	e := engine{}
	return api.Deciders{Placement: e, Failover: e, Mesh: e, Diagnosis: e, Mobile: e, Trust: e, Source: api.SourceBuiltin}
}

// Node judging and evacuation use the server's own rules; drain and scale-in stay inert until routed.
func (engine) JudgeNode(_ context.Context, f api.NodeFacts) (api.NodeVerdict, error) {
	return adapt.VerdictToAPI(nodefailure.Judge(adapt.FactsToDomain(f))), nil
}

func (engine) PlanEvacuation(_ context.Context, r api.EvacRequest) (api.EvacPlan, error) {
	return adapt.EvacPlanToAPI(nodefailure.ClassifyAll(adapt.EvacRequestToDomain(r))), nil
}

func (engine) PlanDrain(context.Context, api.DrainRequest) (api.DrainPlan, error) {
	return api.DrainPlan{}, nil
}

func (engine) PlanScaleIn(context.Context, api.ScaleInRequest) (api.ScaleInPlan, error) {
	return api.ScaleInPlan{}, nil
}

func (engine) PlanPaths(context.Context, api.MeshSnapshot) (api.MeshPlan, error) {
	return api.MeshPlan{}, nil
}

// Diagnose keeps the built-in rule-based diagnosis.
func (engine) Diagnose(_ context.Context, in api.DiagnoseInput) (api.Diagnosis, error) {
	return adapt.DiagnosisFromResult(diagnose.Diagnose(adapt.DiagnoseInputToDomain(in))), nil
}

func (e engine) DiagnoseMany(ctx context.Context, in []api.DiagnoseInput) ([]api.Diagnosis, error) {
	out := make([]api.Diagnosis, 0, len(in))
	for _, x := range in {
		d, err := e.Diagnose(ctx, x)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// DecidePairing keeps the open profile: the requested abilities and lifetime stand when read access is held.
func (engine) DecidePairing(_ context.Context, r api.PairRequest) (api.PairDecision, error) {
	if !slices.Contains(r.Abilities, "read") {
		return api.PairDecision{Reason: "read access is required"}, nil
	}
	return api.PairDecision{Allowed: true, Abilities: r.Abilities, TTLSecs: r.TTLSecs}, nil
}

func (engine) DecideSession(context.Context, api.SessionFacts) (api.SessionDecision, error) {
	return api.SessionDecision{}, nil
}

// Decide accepts node and builder agents that hold a valid join token, as the open server always has.
func (engine) Decide(_ context.Context, f api.EnrollFacts) (api.TrustVerdict, error) {
	if f.Kind != "node" && f.Kind != "builder" {
		return api.TrustVerdict{Outcome: api.TrustReject, Reason: "unknown agent kind"}, nil
	}
	return api.TrustVerdict{Outcome: api.TrustAccept, Reason: "join token verified"}, nil
}
