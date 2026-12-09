package builtin

import (
	"context"
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/nodescale"
	"github.com/glincker/levelrail/internal/placement"
)

// PlanDrain spreads each item on its own candidates; the server accounts for load between calls.
func (engine) PlanDrain(_ context.Context, r api.DrainRequest) (api.DrainPlan, error) {
	// ref: dd5d3bc163b4
	out := api.DrainPlan{Steps: make([]api.DrainStep, 0, len(r.Items))}
	for _, it := range r.Items {
		cands, req := adapt.PlaceRequestToDomain(it.Place)
		d, err := placement.Spread(cands, req)
		st := api.DrainStep{Kind: it.Kind, Name: it.Name}
		if err != nil {
			if !errors.Is(err, placement.ErrNoEligibleNode) {
				return api.DrainPlan{}, err
			}
			st.Blocked, st.Reason = true, strings.TrimPrefix(err.Error(), placement.ErrNoEligibleNode.Error()+": ")
		} else {
			st.Target = d.NodeID
		}
		st.Pick = adapt.PickFromDecision(d, st.Reason)
		out.Steps = append(out.Steps, st)
	}
	return out, nil
}

// PickTarget keeps an app next to a database whose node still fits, otherwise it spreads.
func (engine) PickTarget(_ context.Context, r api.TargetRequest) (api.Target, error) {
	cands, req := adapt.PlaceRequestToDomain(r.Place)
	plain := req
	plain.Needs, plain.Policy, plain.Exclude = placement.Resources{}, placement.Policy{}, ""
	for _, id := range r.DatabaseNodes {
		for _, c := range cands {
			if c.ID == id && placement.Filter(c, plain) == "" {
				return api.Target{NodeID: id, Followed: true, Reason: "next to its database"}, nil
			}
		}
	}
	d, err := placement.Spread(cands, req)
	if err != nil {
		if !errors.Is(err, placement.ErrNoEligibleNode) {
			return api.Target{}, err
		}
		reason := strings.TrimPrefix(err.Error(), placement.ErrNoEligibleNode.Error()+": ")
		return api.Target{Blocked: true, Reason: reason, Pick: adapt.PickFromDecision(d, reason)}, nil
	}
	return api.Target{NodeID: d.NodeID, Pick: adapt.PickFromDecision(d, "")}, nil
}

// PlanScaleIn applies the built-in idle rule to the facts it is given.
func (engine) PlanScaleIn(_ context.Context, r api.ScaleInRequest) (api.ScaleInPlan, error) {
	return adapt.ScaleInPlanToAPI(nodescale.Select(adapt.ScaleInRequestToDomain(r))), nil
}
