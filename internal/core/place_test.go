package core_test

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/core"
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
