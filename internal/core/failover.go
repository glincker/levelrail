package core

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/nodefailure"
	"github.com/glincker/levelrail/internal/placement"
)

// JudgeNode asks the active failover decider for the next phase of a node. A failing decider or an
// unusable phase returns an error, so the caller freezes the node instead of falling back to another policy.
func JudgeNode(ctx context.Context, f nodefailure.Facts) (nodefailure.Verdict, error) {
	// ref: 93823f779641
	v, err := Get().Failover.JudgeNode(ctx, adapt.FactsToAPI(f))
	if err != nil {
		return nodefailure.Verdict{}, err
	}
	if !nodefailure.ValidPhase(v.Phase) {
		return nodefailure.Verdict{}, fmt.Errorf("unknown phase %q", v.Phase)
	}
	return adapt.VerdictToDomain(v), nil
}

// PlanEvacuation asks the active failover decider to classify the resources on a failing node.
// The server validates the steps and picks every target itself.
func PlanEvacuation(ctx context.Context, nodeID string, rs []nodefailure.Resource) ([]nodefailure.Step, error) {
	return PlanEvacuationFor(ctx, nodeID, rs, nil, placement.Policy{})
}

// PlanEvacuationFor is PlanEvacuation with the healthy nodes and their free capacity, so the
// decider can check room. Steps come back in the order the server should work through them.
func PlanEvacuationFor(ctx context.Context, nodeID string, rs []nodefailure.Resource, targets []placement.Candidate, pol placement.Policy) ([]nodefailure.Step, error) {
	p, err := Get().Failover.PlanEvacuation(ctx, adapt.EvacRequestToAPI(nodeID, rs, targets, pol))
	if err != nil {
		return nil, err
	}
	return adapt.EvacPlanToDomain(p), nil
}
