package autoscale

import (
	"context"
	"strings"
	"testing"
	"time"
)

func scaleDownSetup(floor int, mod func(*Policy)) (*fakeStore, *Controller) {
	p := testPolicy()
	if mod != nil {
		mod(&p)
	}
	f, now := newFakeStore(p, 6), t0
	f.states["web"] = State{App: "web", DownSince: t0.Add(-time.Hour), DownFloor: 2, Reason: ReasonStabilizing}
	c, _ := newController(f, &fakeSignals{reading: Reading{Value: 10, Known: true}, headroom: -1}, &now)
	c.MinAvailable = func(context.Context, string, int) int { return floor }
	return f, c
}

func TestScaleDownHeldWhenBudgetForbidsAnyRemoval(t *testing.T) {
	f, c := scaleDownSetup(6, nil)
	if err := c.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := f.states["web"]
	if f.replicas["web"] != 6 || st.Reason != ReasonDisruptionBudget || st.BlockedBy != BlockedDisruption {
		t.Fatalf("replicas=%d reason=%s blocked=%s", f.replicas["web"], st.Reason, st.BlockedBy)
	}
	if !strings.Contains(st.Message, "min_available of 6") {
		t.Fatalf("message = %q", st.Message)
	}
}

func TestScaleDownTrimmedToTheBudgetFloor(t *testing.T) {
	f, c := scaleDownSetup(4, func(p *Policy) { p.MaxStepDown = 4 })
	if err := c.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.replicas["web"] != 4 {
		t.Fatalf("replicas = %d, want 4", f.replicas["web"])
	}
}

func TestScaleDownUnaffectedWhenBudgetOffOrRoomy(t *testing.T) {
	for name, floor := range map[string]int{"off": 0, "roomy": 5} {
		f, c := scaleDownSetup(floor, nil)
		if err := c.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		if f.replicas["web"] != 5 {
			t.Fatalf("%s: replicas = %d, want 5", name, f.replicas["web"])
		}
	}
}
