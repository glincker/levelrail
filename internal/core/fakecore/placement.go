package fakecore

import (
	"context"
	"errors"
	"sort"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/placement"
)

func (engine) Rank(_ context.Context, r api.PlaceRequest) (api.PlaceResult, error) {
	// ref: 7bfc063807ca
	cands, req := adapt.PlaceRequestToDomain(r)
	out := make([]api.Evaluation, 0, len(cands))
	for _, c := range cands {
		reason := placement.Filter(c, req)
		out = append(out, api.Evaluation{NodeID: c.ID, Name: c.Name, Eligible: reason == "", Reason: reason, Load: c.Load})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Load < out[j].Load })
	return api.PlaceResult{Evaluations: out}, nil
}

func (e engine) Spread(ctx context.Context, r api.PlaceRequest) (api.Pick, error) {
	res, _ := e.Rank(ctx, r)
	for _, ev := range res.Evaluations {
		if ev.Eligible {
			return api.Pick{NodeID: ev.NodeID, Why: "fake", Considered: res.Evaluations}, nil
		}
	}
	return api.Pick{Refusal: "fake: no eligible node", Considered: res.Evaluations}, nil
}

func (e engine) Check(ctx context.Context, r api.PlaceRequest) (api.Evaluation, error) {
	res, _ := e.Rank(ctx, r)
	if len(res.Evaluations) != 1 {
		return api.Evaluation{}, errors.New("check takes exactly one candidate")
	}
	return res.Evaluations[0], nil
}

func (e engine) Simulate(ctx context.Context, r api.SimRequest) (api.SimResult, error) {
	res, err := e.Rank(ctx, r.Place)
	out := api.SimResult{Result: res}
	for range max(r.Count, 0) {
		pick, _ := e.Spread(ctx, r.Place)
		out.Picks = append(out.Picks, pick)
	}
	return out, err
}
