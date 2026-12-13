package builtin

import (
	"context"
	"errors"
	"strings"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core/adapt"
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
	// An explicit target is the operator's choice, so a missing traffic path warns elsewhere instead of refusing.
	c := cands[0]
	c.Unreachable = false
	reason := placement.Filter(c, req)
	return api.Evaluation{NodeID: c.ID, Eligible: reason == "", Reason: reason}, nil
}

func (e engine) Simulate(ctx context.Context, r api.SimRequest) (api.SimResult, error) {
	res, err := e.Rank(ctx, r.Place)
	if err != nil || r.Count <= 1 {
		return api.SimResult{Result: res}, err
	}
	// Each replica adds its load to the node it lands on, so later replicas see the earlier ones.
	cands, req := adapt.PlaceRequestToDomain(r.Place)
	out := api.SimResult{Result: res}
	for range r.Count {
		d, err := placement.Spread(cands, req)
		if err != nil && !errors.Is(err, placement.ErrNoEligibleNode) {
			return api.SimResult{}, err
		}
		refusal := ""
		if err != nil {
			refusal = strings.TrimPrefix(err.Error(), placement.ErrNoEligibleNode.Error()+": ")
		}
		out.Picks = append(out.Picks, adapt.PickFromDecision(d, refusal))
		if d.NodeID == "" {
			continue
		}
		for i := range cands {
			if cands[i].ID == d.NodeID {
				cands[i].Load++
				cands[i].Requested = cands[i].Requested.Add(req.Needs)
			}
		}
	}
	return out, nil
}
