// Package builtin holds the default deciders: the server's own scheduling and diagnosis rules.
package builtin

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/placement"
)

type engine struct{}

// New returns the default deciders used when no other set is installed.
func New() api.Deciders {
	// ref: b7021bd4a6e8
	e := engine{}
	return api.Deciders{Placement: e, Failover: e, Mesh: e, Diagnosis: e, Mobile: e, Trust: e, Source: api.SourceBuiltin}
}

func (engine) Rank(_ context.Context, r api.PlaceRequest) (api.PlaceResult, error) {
	cands, req := adapt.PlaceRequestToDomain(r)
	out := make([]api.Evaluation, 0, len(cands))
	for _, c := range cands {
		out = append(out, adapt.EvaluationFromDomain(placement.Evaluate(c, req)))
	}
	return api.PlaceResult{Evaluations: out}, nil
}

func (engine) Spread(_ context.Context, r api.PlaceRequest) (api.Pick, error) {
	cands, req := adapt.PlaceRequestToDomain(r)
	d, err := placement.Spread(cands, req)
	if err != nil {
		if !errors.Is(err, placement.ErrNoEligibleNode) {
			return api.Pick{}, err
		}
		return adapt.PickFromDecision(d, strings.TrimPrefix(err.Error(), placement.ErrNoEligibleNode.Error()+": ")), nil
	}
	return adapt.PickFromDecision(d, ""), nil
}

func (engine) Check(_ context.Context, r api.PlaceRequest) (api.Evaluation, error) {
	cands, req := adapt.PlaceRequestToDomain(r)
	if len(cands) != 1 {
		return api.Evaluation{}, errors.New("check takes exactly one candidate")
	}
	reason := placement.Filter(cands[0], req)
	return api.Evaluation{NodeID: cands[0].ID, Eligible: reason == "", Reason: reason}, nil
}

func (e engine) Simulate(ctx context.Context, r api.SimRequest) (api.SimResult, error) {
	res, err := e.Rank(ctx, r.Place)
	return api.SimResult{Result: res}, err
}

// The failover, drain and scale-in methods stay inert: the server runs its own rules for them directly.
func (engine) JudgeNode(_ context.Context, s api.NodeSnapshot) (api.NodeVerdict, error) {
	return api.NodeVerdict{NextState: s.PriorState, Healthy: s.Healthy}, nil
}

func (engine) PlanEvacuation(context.Context, api.EvacRequest) (api.EvacPlan, error) {
	return api.EvacPlan{}, nil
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
