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
