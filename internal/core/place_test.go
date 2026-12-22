package core_test

import (
	"context"
	"reflect"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/core/fakecore"
	"github.com/glincker/levelrail/internal/placement"
)

func TestEvaluateMatchesScheduler(t *testing.T) {
	t.Cleanup(core.Reset)
	cands := []placement.Candidate{
		{ID: "a", Name: "a", Schedulable: true, Online: true, Labels: map[string]string{"zone": "x"}, Taints: []placement.Taint{{Key: "k", Effect: placement.EffectNoSchedule}}},
		{ID: "b", Name: "b", Schedulable: true, Online: true, Labels: map[string]string{"zone": "y"}},
		{ID: "c", Name: "c", Schedulable: false, Online: true},
	}
	req := placement.Request{Selector: placement.Selector{"zone": "y"}, Policy: placement.DefaultPolicy()}
	got := core.Evaluate(context.Background(), cands, req)
	for _, c := range cands {
		want := placement.Evaluate(c, req)
		if got[c.ID].Eligible != want.Eligible || got[c.ID].Reason != want.Reason {
			t.Fatalf("%s: got %+v want %+v", c.ID, got[c.ID], want)
		}
	}
}

type skipDecider struct{ api.Placement }

func (skipDecider) Rank(context.Context, api.PlaceRequest) (api.PlaceResult, error) {
	return api.PlaceResult{}, nil
}

func TestEvaluateFillsSkippedNodes(t *testing.T) {
	t.Cleanup(core.Reset)
	core.Set(api.Deciders{Placement: skipDecider{}})
	got := core.Evaluate(context.Background(), []placement.Candidate{{ID: "a"}}, placement.Request{})
	if got["a"].Eligible || got["a"].Reason != core.ReasonPaused {
		t.Fatalf("skipped node %+v", got["a"])
	}
}

func TestSpreadAndCheckMatchScheduler(t *testing.T) {
	t.Cleanup(core.Reset)
	cands := []placement.Candidate{
		{ID: "a", Name: "a", Schedulable: true, Online: true, Load: 3},
		{ID: "b", Name: "b", Schedulable: true, Online: true, Load: 1},
		{ID: "c", Name: "c", Online: true},
	}
	req := placement.Request{Policy: placement.DefaultPolicy()}
	want, wantErr := placement.Spread(cands, req)
	got, err := core.Spread(context.Background(), cands, req)
	if err != nil || wantErr != nil || got.NodeID != want.NodeID || got.Why != want.Why || len(got.Rejected) != len(want.Rejected) {
		t.Fatalf("spread got %+v %v want %+v %v", got, err, want, wantErr)
	}
	if e, w := core.Check(context.Background(), cands[2], req), placement.Check(cands[2], req); e == nil || e.Error() != w.Error() {
		t.Fatalf("check got %v want %v", e, w)
	}
	core.Set(fakecore.New())
	if _, err := core.Spread(context.Background(), cands[2:], req); err == nil {
		t.Fatal("fake spread picked an ineligible node")
	}
}

func TestSimulateMatchesScheduler(t *testing.T) {
	t.Cleanup(core.Reset)
	cands := []placement.Candidate{
		{ID: "a", Name: "a", Schedulable: true, Online: true, Labels: map[string]string{"zone": "x"}},
		{ID: "b", Name: "b", Schedulable: true, Online: true, Labels: map[string]string{"zone": "y"}},
		{ID: "c", Name: "c", Schedulable: false, Online: true},
	}
	req := placement.Request{Policy: placement.DefaultPolicy()}
	for _, count := range []int{1, 4} {
		got := core.Simulate(context.Background(), cands, req, count)
		want := placement.Simulate(cands, req, count)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("count %d: got %+v want %+v", count, got, want)
		}
	}
	dead := func(c placement.Candidate) bool { return c.ID == "a" }
	work := []placement.Workload{{Name: "w", NodeID: "a"}}
	if got, want := core.FailNodes(context.Background(), cands, work, dead), placement.FailNodes(cands, work, dead); !reflect.DeepEqual(got, want) {
		t.Fatalf("fail: got %+v want %+v", got, want)
	}
}

// blindDecider is an engine older than protocol 1.6: it drops the CPU facts before deciding.
type blindDecider struct{ api.Placement }

func blind(r api.PlaceRequest) api.PlaceRequest {
	r.ImageArchs = nil
	return r
}

func (b blindDecider) Rank(ctx context.Context, r api.PlaceRequest) (api.PlaceResult, error) {
	return b.Placement.Rank(ctx, blind(r))
}

func (b blindDecider) Spread(ctx context.Context, r api.PlaceRequest) (api.Pick, error) {
	return b.Placement.Spread(ctx, blind(r))
}

func (b blindDecider) Check(ctx context.Context, r api.PlaceRequest) (api.Evaluation, error) {
	return b.Placement.Check(ctx, blind(r))
}

type blindFailover struct{ api.Failover }

func (b blindFailover) PlanDrain(ctx context.Context, r api.DrainRequest) (api.DrainPlan, error) {
	for i := range r.Items {
		r.Items[i].Place = blind(r.Items[i].Place)
	}
	return b.Failover.PlanDrain(ctx, r)
}

func (b blindFailover) PickTarget(ctx context.Context, r api.TargetRequest) (api.Target, error) {
	r.Place = blind(r.Place)
	return b.Failover.PickTarget(ctx, r)
}

func TestArchIsKeptWithAnyDecider(t *testing.T) {
	t.Cleanup(core.Reset)
	ctx := context.Background()
	x86 := placement.Candidate{ID: "x86", Schedulable: true, Online: true, Arch: "amd64"}
	arm := placement.Candidate{ID: "arm", Schedulable: true, Online: true, Arch: "arm64", Load: 9}
	both, req := []placement.Candidate{x86, arm}, placement.Request{ImageArchs: []string{"arm64"}}
	core.Reset()
	old := core.Get()
	old.Placement, old.Failover = blindDecider{old.Placement}, blindFailover{old.Failover}
	for name, use := range map[string]func(){"builtin": core.Reset, "older engine": func() { core.Set(old) }} {
		use()
		spread, err1 := core.Spread(ctx, both, req)
		drain, err2 := core.PlanDrain(ctx, "app", "web", both, req)
		target, _, err3 := core.PickTarget(ctx, "app", "web", "", both, req, nil)
		if err1 != nil || err2 != nil || err3 != nil || spread.NodeID != "arm" || drain.NodeID != "arm" || target.NodeID != "arm" {
			t.Fatalf("%s: spread %q %v, drain %q %v, target %q %v", name, spread.NodeID, err1, drain.NodeID, err2, target.NodeID, err3)
		}
		if ev := core.Evaluate(ctx, both, req)["x86"]; ev.Eligible || ev.Reason == "" {
			t.Fatalf("%s: x86 evaluation %+v", name, ev)
		}
		if err := core.Check(ctx, x86, req); err == nil {
			t.Fatalf("%s: check accepted amd64", name)
		}
		if _, err := core.Spread(ctx, both[:1], req); err == nil {
			t.Fatalf("%s: placed an arm only image on amd64", name)
		}
	}
}
