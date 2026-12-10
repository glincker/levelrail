package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/core/builtin"
	"github.com/glincker/levelrail/internal/nodescale"
	"github.com/glincker/levelrail/internal/placement"
)

type downFailover struct{ api.Failover }

func (downFailover) PlanDrain(context.Context, api.DrainRequest) (api.DrainPlan, error) {
	return api.DrainPlan{}, errors.New("down")
}

func (downFailover) PickTarget(context.Context, api.TargetRequest) (api.Target, error) {
	return api.Target{}, errors.New("down")
}

func (downFailover) PlanScaleIn(context.Context, api.ScaleInRequest) (api.ScaleInPlan, error) {
	return api.ScaleInPlan{}, errors.New("down")
}

type rogueFailover struct{ api.Failover }

func (rogueFailover) PickTarget(context.Context, api.TargetRequest) (api.Target, error) {
	return api.Target{NodeID: "ghost", Followed: true}, nil
}

func nodes() []placement.Candidate {
	return []placement.Candidate{
		{ID: "a", Schedulable: true, Online: true, Load: 3},
		{ID: "b", Schedulable: true, Online: true, Load: 1},
		{ID: "c", Schedulable: true, Online: true, Load: 2},
	}
}

func TestPlanDrainAndPickTargetMatchSpread(t *testing.T) {
	t.Cleanup(core.Reset)
	ctx := context.Background()
	req := placement.Request{Exclude: "a"}
	want, err := placement.Spread(nodes(), req)
	if err != nil {
		t.Fatal(err)
	}
	d, err := core.PlanDrain(ctx, "app", "web", nodes(), req)
	if err != nil || d.NodeID != want.NodeID {
		t.Fatalf("drain %+v err %v want %s", d, err, want.NodeID)
	}
	d, followed, err := core.PickTarget(ctx, "app", "web", "a", nodes(), req, nil)
	if err != nil || followed || d.NodeID != want.NodeID {
		t.Fatalf("target %+v followed %v err %v", d, followed, err)
	}
	d, followed, err = core.PickTarget(ctx, "app", "web", "a", nodes(), req, []string{"c"})
	if err != nil || followed || d.NodeID != want.NodeID {
		t.Fatalf("a database node needs the decision engine: %+v followed %v err %v", d, followed, err)
	}
	_, _, err = core.PickTarget(ctx, "app", "web", "a", nodes(), placement.Request{Exclude: "a", Selector: placement.Selector{"x": "y"}}, nil)
	if !errors.Is(err, placement.ErrNoEligibleNode) || errors.Is(err, core.ErrPaused) {
		t.Fatalf("no fit must be a plain refusal, got %v", err)
	}
}

func TestDownDeciderPausesInsteadOfFallingBack(t *testing.T) {
	t.Cleanup(core.Reset)
	ctx := context.Background()
	d := builtin.New()
	d.Failover = downFailover{d.Failover}
	core.Set(d)
	if _, err := core.PlanDrain(ctx, "app", "web", nodes(), placement.Request{}); !errors.Is(err, core.ErrPaused) {
		t.Fatalf("drain: %v", err)
	}
	if _, _, err := core.PickTarget(ctx, "app", "web", "a", nodes(), placement.Request{}, nil); !errors.Is(err, core.ErrPaused) {
		t.Fatalf("target: %v", err)
	}
	if _, err := core.ScaleInSelector(ctx, nodescale.Selection{}); !errors.Is(err, core.ErrPaused) {
		t.Fatalf("scale in: %v", err)
	}
	d.Failover = rogueFailover{d.Failover}
	core.Set(d)
	if _, _, err := core.PickTarget(ctx, "app", "web", "a", nodes(), placement.Request{}, []string{"c"}); !errors.Is(err, core.ErrPaused) {
		t.Fatalf("a node outside the candidates must be refused: %v", err)
	}
}

func TestScaleInSelectorMatchesBuiltinRule(t *testing.T) {
	t.Cleanup(core.Reset)
	on := map[string]string{nodescale.LabelAutoscale: nodescale.LabelAutoscaleOn}
	in := nodescale.Selection{IdleMinutes: 10, Facts: []nodescale.Fact{
		{Node: nodescale.Node{ID: "x", Provisioned: true, Labels: on}, IdleMinutes: 30},
		{Node: nodescale.Node{ID: "y", Provisioned: true, Labels: on}, IdleMinutes: 5},
		{Node: nodescale.Node{ID: "z", Provisioned: true, Labels: on}, Busy: true},
	}}
	got, err := core.ScaleInSelector(context.Background(), in)
	if err != nil || len(got) != 1 || got[0].NodeID != "x" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestSimulateCountPlacesReplicasInTurn(t *testing.T) {
	t.Cleanup(core.Reset)
	res, err := core.Get().Placement.Simulate(context.Background(), api.SimRequest{Count: 3, Place: api.PlaceRequest{Candidates: []api.Candidate{
		{NodeID: "a", Schedulable: true, Online: true}, {NodeID: "b", Schedulable: true, Online: true}}}})
	if err != nil || len(res.Picks) != 3 || res.Picks[0].NodeID == res.Picks[1].NodeID {
		t.Fatalf("picks %+v err %v", res.Picks, err)
	}
}

type reasonOnlyFailover struct{ api.Failover }

// A 1.1 engine may leave the step reason empty and explain in the plan's Reasons list.
func (reasonOnlyFailover) PlanDrain(context.Context, api.DrainRequest) (api.DrainPlan, error) {
	return api.DrainPlan{Order: []string{"app/web"}, Reasons: []string{"no node has room"},
		Steps: []api.DrainStep{{Kind: "app", Name: "web", Blocked: true}}}, nil
}

type bareFailover struct{ api.Failover }

// A 1.0 engine sends no order or reasons.
func (bareFailover) PlanDrain(context.Context, api.DrainRequest) (api.DrainPlan, error) {
	return api.DrainPlan{Steps: []api.DrainStep{{Kind: "app", Name: "web", Blocked: true}}}, nil
}

func TestPlanDrainReadsPlanReasons(t *testing.T) {
	t.Cleanup(core.Reset)
	d := builtin.New()
	d.Failover = reasonOnlyFailover{d.Failover}
	core.Set(d)
	_, err := core.PlanDrain(context.Background(), "app", "web", nodes(), placement.Request{})
	if !errors.Is(err, placement.ErrNoEligibleNode) || !strings.Contains(err.Error(), "no node has room") {
		t.Fatalf("got %v", err)
	}
	d.Failover = bareFailover{d.Failover}
	core.Set(d)
	_, err = core.PlanDrain(context.Background(), "app", "web", nodes(), placement.Request{})
	if !errors.Is(err, placement.ErrNoEligibleNode) || errors.Is(err, core.ErrPaused) {
		t.Fatalf("a 1.0 plan must still be a plain refusal: %v", err)
	}
}
