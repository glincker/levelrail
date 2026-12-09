package builtin

import (
	"context"
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/placement"
)

func (engine) Rank(_ context.Context, r api.PlaceRequest) (api.PlaceResult, error) {
	// ref: a74f5de74923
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
