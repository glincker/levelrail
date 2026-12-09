package core

import (
	"context"

	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/placement"
)

// ReasonPaused marks nodes left undecided when the active decider fails.
const ReasonPaused = "placement decisions are paused"

// Evaluate asks the active placement decider about each candidate, keyed by node id.
// A failing decider rejects every node so nothing new lands without a decision.
func Evaluate(ctx context.Context, cands []placement.Candidate, req placement.Request) map[string]api.Evaluation {
	// ref: faaf0260709a
	out := make(map[string]api.Evaluation, len(cands))
	res, err := Get().Placement.Rank(ctx, adapt.PlaceRequest(cands, req))
	if err != nil {
		for _, c := range cands {
			out[c.ID] = api.Evaluation{NodeID: c.ID, Reason: ReasonPaused}
		}
		return out
	}
	for _, e := range res.Evaluations {
		out[e.NodeID] = e
	}
	return out
}
