package core

import (
	"context"
	"errors"
	"fmt"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/placement"
)

// ErrPaused marks a decision the active decider could not make. Callers freeze and retry later.
var ErrPaused = errors.New(ReasonPaused)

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
	// A node the decider skipped is undecided, so it must not read as eligible or as an empty rejection.
	for _, c := range cands {
		if _, ok := out[c.ID]; !ok {
			out[c.ID] = api.Evaluation{NodeID: c.ID, Reason: ReasonPaused}
		}
		if reason := placement.CPUReason(c, req); reason != "" && out[c.ID].Eligible {
			ev := out[c.ID]
			ev.Eligible, ev.Reason = false, reason
			out[c.ID] = ev
		}
	}
	return out
}

// onRunnable repeats a decision without the nodes that cannot run the image when the decider
// picked one of them, which only an engine older than protocol 1.6 does.
func onRunnable(cands []placement.Candidate, req placement.Request, decide func([]placement.Candidate) (placement.Decision, error)) (placement.Decision, error) {
	d, err := decide(cands)
	if err != nil {
		return d, err
	}
	for _, c := range cands {
		reason := placement.CPUReason(c, req)
		if c.ID != d.NodeID || reason == "" {
			continue
		}
		fit := placement.Runnable(cands, req)
		if len(fit) == 0 {
			return placement.Decision{}, placement.Refusal(c, reason)
		}
		return decide(fit)
	}
	return d, nil
}

// Spread asks the active placement decider for one node. A failing decider, or a pick that is not
// an eligible candidate, refuses the placement so nothing lands on an unchecked node.
func Spread(ctx context.Context, cands []placement.Candidate, req placement.Request) (placement.Decision, error) {
	return onRunnable(cands, req, func(cs []placement.Candidate) (placement.Decision, error) { return spread(ctx, cs, req) })
}

func spread(ctx context.Context, cands []placement.Candidate, req placement.Request) (placement.Decision, error) {
	pick, err := Get().Placement.Spread(ctx, adapt.PlaceRequest(cands, req))
	paused := fmt.Errorf("%w: %w", placement.ErrNoEligibleNode, ErrPaused)
	if err != nil {
		return placement.Decision{}, paused
	}
	// A decider that predates reachability may still pick a node nothing can route to; refuse it.
	for _, c := range cands {
		if c.ID == pick.NodeID && c.Unreachable {
			return placement.Decision{}, fmt.Errorf("%w: %s", placement.ErrNoEligibleNode, placement.ReasonUnreachable)
		}
	}
	return decide(pick, req)
}

// decide turns a decider pick into a decision and rejects a pick that is not an eligible candidate.
func decide(pick api.Pick, req placement.Request) (placement.Decision, error) {
	paused := fmt.Errorf("%w: %w", placement.ErrNoEligibleNode, ErrPaused)
	d := placement.Decision{NodeID: pick.NodeID, Why: pick.Why, Needs: req.Needs, Policy: req.Policy.Resolved(), Warnings: pick.Warnings,
		Considered: make([]placement.Evaluation, 0, len(pick.Considered))}
	for _, e := range pick.Considered {
		pe := adapt.EvaluationToDomain(e)
		d.Considered = append(d.Considered, pe)
		if !pe.Eligible {
			d.Rejected = append(d.Rejected, placement.Rejection{NodeID: pe.NodeID, Reason: pe.Reason})
		}
	}
	if pick.NodeID == "" {
		return d, fmt.Errorf("%w: %s", placement.ErrNoEligibleNode, pick.Refusal)
	}
	for _, e := range d.Considered {
		if e.NodeID == pick.NodeID && e.Eligible {
			return d, nil
		}
	}
	return placement.Decision{}, paused
}

// Check asks the active placement decider whether one explicit target may take req.
func Check(ctx context.Context, c placement.Candidate, req placement.Request) error {
	ev, err := Get().Placement.Check(ctx, adapt.PlaceRequest([]placement.Candidate{c}, req))
	if err != nil {
		return fmt.Errorf("%w: %w", placement.ErrNoEligibleNode, ErrPaused)
	}
	if ev.Eligible {
		if reason := placement.CPUReason(c, req); reason != "" {
			return placement.Refusal(c, reason)
		}
		return nil
	}
	return placement.Refusal(c, ev.Reason)
}
