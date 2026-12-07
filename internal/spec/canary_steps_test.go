package spec

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/canarypolicy"
)

func TestCanaryStepsOverlay(t *testing.T) {
	base := canarypolicy.DefaultPolicy(func(string) string { return "" })
	c := &Canary{Steps: []CanaryStep{{Weight: 10, Pause: "5m"}, {Weight: 50, Pause: "manual"}, {Weight: 100}}}
	p, err := c.Policy(base)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Stages) != 3 || p.Stages[1] != 50 || p.Pauses[0] != 5*time.Minute || p.Pauses[1] != canarypolicy.ManualPause || p.PauseFor(2) != base.Interval {
		t.Fatalf("policy = %+v", p)
	}
	if len(base.Stages) != 4 || base.Pauses != nil {
		t.Fatalf("base mutated: %+v", base)
	}
	for name, bad := range map[string]*Canary{
		"both":      {Stages: []int{10, 50}, Steps: []CanaryStep{{Weight: 10}}},
		"bad pause": {Steps: []CanaryStep{{Weight: 10, Pause: "soon"}}},
		"order":     {Steps: []CanaryStep{{Weight: 50}, {Weight: 10}}},
	} {
		if _, err := bad.Policy(base); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
