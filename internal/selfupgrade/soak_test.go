package selfupgrade

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSoakFailureRollsBackOnce(t *testing.T) {
	h := newFakeHost(t)
	d := h.deps()
	calls := 0
	d.SoakInterval = time.Millisecond
	d.SoakProbe = func(context.Context) error {
		calls++
		if calls == 2 {
			return errors.New("503 from readyz")
		}
		return nil
	}
	r := req()
	r.SoakWindow = time.Second
	a, err := Apply(context.Background(), d, r)
	if !errors.Is(err, ErrSoakFailed) || a.Outcome != OutcomeRolledBack || a.FailedStep != StepSoak {
		t.Fatalf("outcome=%s step=%s err=%v", a.Outcome, a.FailedStep, err)
	}
	if h.read(h.bin) != "OLD" || h.stops != 2 {
		t.Fatalf("binary=%q stops=%d, want OLD and one restore", h.read(h.bin), h.stops)
	}
	if got := a.Steps[len(a.Steps)-2]; got.Name != StepSoak || got.Status != StatusFailed || got.Detail == "" {
		t.Fatalf("soak step not journaled with cause: %+v", got)
	}
}

func TestSoakHealthySettlesAndZeroSkips(t *testing.T) {
	h := newFakeHost(t)
	d := h.deps()
	d.SoakInterval = time.Millisecond
	d.SoakProbe = func(context.Context) error { return nil }
	r := req()
	r.SoakWindow = 20 * time.Millisecond
	if a, err := Apply(context.Background(), d, r); err != nil || a.Outcome != OutcomeSucceeded {
		t.Fatalf("outcome=%s err=%v", a.Outcome, err)
	}
	h2 := newFakeHost(t)
	d2 := h2.deps()
	d2.SoakProbe = func(context.Context) error { return errors.New("must not run") }
	if a, err := Apply(context.Background(), d2, req()); err != nil || a.Outcome != OutcomeSucceeded {
		t.Fatalf("soak 0: outcome=%s err=%v", a.Outcome, err)
	}
}
