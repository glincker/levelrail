package core

import (
	"context"
	"errors"
	"fmt"
	"slices"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core/adapt"
	"github.com/glincker/levelrail/internal/nodescale"
	"github.com/glincker/levelrail/internal/placement"
)

// PlanDrain asks the active failover decider where one drained resource goes. A failing decider
// returns an error wrapping ErrPaused, and a target that is not an eligible candidate is refused.
func PlanDrain(ctx context.Context, kind, name string, cands []placement.Candidate, req placement.Request) (placement.Decision, error) {
	// ref: 6f3cc0d572d4
	return onRunnable(cands, req, func(cs []placement.Candidate) (placement.Decision, error) { return planDrain(ctx, kind, name, cs, req) })
}

func planDrain(ctx context.Context, kind, name string, cands []placement.Candidate, req placement.Request) (placement.Decision, error) {
	plan, err := Get().Failover.PlanDrain(ctx, api.DrainRequest{NodeID: req.Exclude, Items: []api.DrainItem{adapt.DrainItem(kind, name, cands, req)}})
	paused := fmt.Errorf("%w: %w", placement.ErrNoEligibleNode, ErrPaused)
	if err != nil || len(plan.Steps) != 1 {
		return placement.Decision{}, paused
	}
	st := plan.Steps[0]
	if st.Blocked || st.Target == "" {
		pick := st.Pick
		pick.NodeID = ""
		d, _ := decide(pick, req)
		return d, fmt.Errorf("%w: %s", placement.ErrNoEligibleNode, drainReason(plan, kind, name, st.Reason))
	}
	pick := st.Pick
	pick.NodeID = st.Target
	return decide(pick, req)
}

// PickTarget asks the active failover decider for the destination of one resource: next to one of
// its databases when that node fits, otherwise the spread choice. followed reports the first case.
// The server validates the answer, so a decider cannot name a node outside the candidates.
func PickTarget(ctx context.Context, kind, name, from string, cands []placement.Candidate, req placement.Request, dbNodes []string) (d placement.Decision, followed bool, err error) {
	d, err = onRunnable(cands, req, func(cs []placement.Candidate) (placement.Decision, error) {
		var derr error
		d, followed, derr = pickTarget(ctx, kind, name, from, cs, req, dbNodes)
		return d, derr
	})
	return d, followed && err == nil, err
}

func pickTarget(ctx context.Context, kind, name, from string, cands []placement.Candidate, req placement.Request, dbNodes []string) (d placement.Decision, followed bool, err error) {
	t, derr := Get().Failover.PickTarget(ctx, adapt.TargetRequest(kind, name, from, cands, req, dbNodes))
	if derr != nil {
		return placement.Decision{}, false, fmt.Errorf("%w: %w", placement.ErrNoEligibleNode, ErrPaused)
	}
	if t.Blocked || t.NodeID == "" {
		pick := t.Pick
		pick.NodeID = ""
		d, _ = decide(pick, req)
		return d, false, fmt.Errorf("%w: %s", placement.ErrNoEligibleNode, t.Reason)
	}
	if t.Followed {
		if !slices.Contains(dbNodes, t.NodeID) || !slices.ContainsFunc(cands, func(c placement.Candidate) bool { return c.ID == t.NodeID }) {
			return placement.Decision{}, false, fmt.Errorf("%w: %w", placement.ErrNoEligibleNode, ErrPaused)
		}
		return placement.Decision{NodeID: t.NodeID, Why: t.Reason, Needs: req.Needs, Policy: req.Policy.Resolved()}, true, nil
	}
	pick := t.Pick
	pick.NodeID = t.NodeID
	d, err = decide(pick, req)
	return d, false, err
}

// ScaleInSelector plugs the active failover decider into the node scale-in worker.
func ScaleInSelector(ctx context.Context, in nodescale.Selection) ([]nodescale.Choice, error) {
	plan, err := Get().Failover.PlanScaleIn(ctx, adapt.ScaleInRequestToAPI(in))
	if err != nil {
		return nil, errors.Join(ErrPaused, err)
	}
	return adapt.ScaleInPlanToDomain(plan), nil
}

// drainReason is the step's reason, else the plan's per item reason (protocol 1.1); a 1.0 engine
// sends neither list and the reason stays as given.
func drainReason(plan api.DrainPlan, kind, name, reason string) string {
	if reason != "" {
		return reason
	}
	if i := slices.Index(plan.Order, kind+"/"+name); i >= 0 && i < len(plan.Reasons) {
		return plan.Reasons[i]
	}
	return reason
}
