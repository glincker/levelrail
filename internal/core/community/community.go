// Package community holds the open default deciders: single server behaviour with honest reasons.
package community

import (
	"context"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/placement"
)

// ReasonUnavailable is appended to reasons for features the community deciders skip.
const ReasonUnavailable = "needs the official core"

type engine struct{}

// New returns the default deciders used when no engine is plugged in.
func New() api.Deciders {
	// ref: b7021bd4a6e8
	e := engine{}
	return api.Deciders{Placement: e, Failover: e, Mesh: e, Diagnosis: e, Mobile: e, Trust: e, Source: api.SourceCommunity}
}

func (engine) Rank(_ context.Context, r api.PlaceRequest) (api.PlaceResult, error) {
	if r.Detail != nil {
		// Full scheduling facts keep the built-in scheduler rules.
		cands, req := adapt.PlaceRequestToDomain(r)
		out := make([]api.Evaluation, 0, len(cands))
		for _, c := range cands {
			out = append(out, adapt.EvaluationFromDomain(placement.Evaluate(c, req)))
		}
		return api.PlaceResult{Evaluations: out}, nil
	}
	out := make([]api.Evaluation, 0, len(r.Candidates))
	for _, c := range r.Candidates {
		ev := api.Evaluation{NodeID: c.NodeID, Eligible: c.Local}
		if !c.Local {
			ev.Reasons = []string{"remote placement " + ReasonUnavailable}
		}
		out = append(out, ev)
	}
	return api.PlaceResult{Evaluations: out}, nil
}

func (e engine) Simulate(ctx context.Context, r api.SimRequest) (api.SimResult, error) {
	res, err := e.Rank(ctx, r.Place)
	return api.SimResult{Result: res}, err
}

func (engine) JudgeNode(_ context.Context, s api.NodeSnapshot) (api.NodeVerdict, error) {
	return api.NodeVerdict{NextState: s.PriorState, Healthy: s.Healthy}, nil
}

func (engine) PlanEvacuation(context.Context, api.EvacRequest) (api.EvacPlan, error) {
	return api.EvacPlan{Reasons: []string{"automatic failover " + ReasonUnavailable}}, nil
}

func (engine) PlanDrain(context.Context, api.DrainRequest) (api.DrainPlan, error) {
	return api.DrainPlan{Reasons: []string{"drain planning " + ReasonUnavailable}}, nil
}

func (engine) PlanScaleIn(context.Context, api.ScaleInRequest) (api.ScaleInPlan, error) {
	return api.ScaleInPlan{Reasons: []string{"scale in " + ReasonUnavailable}}, nil
}

func (engine) JudgeCapacity(_ context.Context, _ api.CapacityRequest) (api.CapacityVerdict, error) {
	return api.CapacityVerdict{Band: "unknown"}, nil
}

func (engine) PlanPaths(context.Context, api.MeshSnapshot) (api.MeshPlan, error) {
	return api.MeshPlan{}, nil
}

// Diagnose keeps the built-in rule-based diagnosis.
func (engine) Diagnose(_ context.Context, in api.DiagnoseInput) (api.Diagnosis, error) {
	return adapt.DiagnosisFromResult(diagnose.Diagnose(adapt.DiagnoseInputToDomain(in))), nil
}

func (engine) ProposeFixes(context.Context, api.DiagnoseInput) ([]api.FixProposal, error) {
	return nil, nil
}

func (engine) DecidePairing(context.Context, api.PairRequest) (api.PairDecision, error) {
	return api.PairDecision{Reason: "mobile pairing " + ReasonUnavailable}, nil
}

func (engine) DecideSession(context.Context, api.SessionFacts) (api.SessionDecision, error) {
	return api.SessionDecision{Reason: "mobile sessions " + ReasonUnavailable}, nil
}

// Decide rejects node agents; builder agents stay open in community mode.
func (engine) Decide(_ context.Context, f api.EnrollFacts) (api.TrustVerdict, error) {
	if f.Kind == "builder" {
		return api.TrustVerdict{Outcome: api.TrustAccept, Reason: "builder agents are open"}, nil
	}
	return api.TrustVerdict{Outcome: api.TrustReject, Reason: "adding servers " + ReasonUnavailable}, nil
}
