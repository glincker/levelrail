package reconcile

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

func TestNudgeController_ClosesBreakerAndQueuesPass(t *testing.T) {
	e := NewEngine(testLogger())
	for i := 0; i < 50; i++ {
		e.guard.Before("application/web")
		e.guard.After("application/web", context.DeadlineExceeded, false)
	}
	e.NudgeController("application/web")
	if !e.guard.Before("application/web") {
		t.Fatal("breaker still open after NudgeController")
	}
	if len(e.nudge) != 1 {
		t.Fatal("no pass queued")
	}
}

type countCtl struct{ n atomic.Int32 }

func (c *countCtl) Name() string { return "count" }
func (c *countCtl) Reconcile(context.Context) (Result, error) {
	c.n.Add(1)
	return Result{}, nil
}

func waitPasses(t *testing.T, c *countCtl, want int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for c.n.Load() < want {
		if time.Now().After(deadline) {
			t.Fatalf("passes = %d, want at least %d", c.n.Load(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRun_BootPassesFireAfterStart(t *testing.T) {
	c := &countCtl{}
	e := NewEngine(testLogger(), c)
	e.SetBootPasses([]time.Duration{20 * time.Millisecond, 60 * time.Millisecond}, 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = e.Run(ctx, nil, time.Hour) }()
	waitPasses(t, c, 3)
}

func TestRun_FirstEventSchedulesLaterPass(t *testing.T) {
	c := &countCtl{}
	e := NewEngine(testLogger(), c)
	e.SetBootPasses(nil, 30*time.Millisecond)
	events := make(chan docker.Event, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = e.Run(ctx, events, time.Hour) }()
	waitPasses(t, c, 1)
	events <- docker.Event{}
	// Event pass plus the debounced pass that sees ports published after it.
	waitPasses(t, c, 3)
}

// A retry of a deploy that kept failing must run on the next pass, not when the
// breaker opened by the earlier failures runs out.
func TestReconcileAll_NewRevisionClosesBreaker(t *testing.T) {
	c := &countingController{name: "application/web", err: errors.New("pull failed")}
	rev := "1"
	e := NewEngine(testLogger())
	e.SetGuard(NewGuard(GuardConfig{BreakerFailures: 2, BreakerBase: time.Hour, BreakerMax: time.Hour}))
	e.SetSource(func(context.Context) ([]Controller, error) { return []Controller{WithRevision(c, rev)}, nil })
	for range 5 {
		e.ReconcileAll(context.Background())
	}
	if got := c.calls.Load(); got != 2 {
		t.Fatalf("runs with an unchanged revision = %d, want 2 before the breaker opens", got)
	}
	rev = "2"
	e.ReconcileAll(context.Background())
	if got := c.calls.Load(); got != 3 {
		t.Fatalf("runs after a new revision = %d, want 3", got)
	}
	for range 5 {
		e.ReconcileAll(context.Background())
	}
	if got := c.calls.Load(); got != 4 {
		t.Fatalf("runs = %d, want the breaker to open again after 2 failures of the new revision", got)
	}
}
