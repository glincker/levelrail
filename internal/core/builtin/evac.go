package builtin

import (
	"context"
	"slices"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/nodefailure"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/store"
)

// noRoomReason is the held reason for a stateless resource no healthy node can take.
const noRoomReason = "no healthy node has room for it"

// PlanEvacuation classifies the resources, orders them by priority (higher first, input order
// kept on ties) and, when the server sent target nodes, holds a stateless resource that no target
// has room for. Capacity is claimed in priority order so the important workloads get the room.
func (engine) PlanEvacuation(_ context.Context, r api.EvacRequest) (api.EvacPlan, error) {
	// ref: 8c0be7cd4b23
	rs := adapt.EvacRequestToDomain(r)
	slices.SortStableFunc(rs, func(a, b nodefailure.Resource) int { return b.Priority - a.Priority })
	steps := nodefailure.ClassifyAll(rs)
	if targets, pol := adapt.EvacTargetsToDomain(r); len(targets) > 0 {
		for i := range steps {
			if steps[i].Class != store.NodeFailureClassReschedule {
				continue
			}
			if !claimRoom(targets, r.NodeID, rs[i].Needs, pol) {
				steps[i].Class, steps[i].Reason = store.NodeFailureClassDecision, noRoomReason
			}
		}
	}
	return adapt.EvacPlanToAPI(steps), nil
}

// claimRoom reserves needs on the first eligible target, lowest id first so it is deterministic.
func claimRoom(targets []placement.Candidate, failed string, needs placement.Resources, pol placement.Policy) bool {
	req := placement.Request{Exclude: failed, Needs: needs, Policy: pol}
	order := make([]int, len(targets))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		switch {
		case targets[a].ID < targets[b].ID:
			return -1
		case targets[a].ID > targets[b].ID:
			return 1
		}
		return 0
	})
	for _, i := range order {
		// Rules per workload are not in the request, so only capacity and node state count here.
		probe := targets[i]
		probe.Taints = nil
		if placement.Evaluate(probe, req).Eligible {
			targets[i].Requested = targets[i].Requested.Add(needs)
			targets[i].Load++
			return true
		}
	}
	return false
}
