package reconcile

import (
	"context"
	"testing"
	"time"
)

type pendingApp struct{ name string }

func (p pendingApp) Name() string { return p.name }
func (p pendingApp) Reconcile(context.Context) (Result, error) {
	return Result{RequeueAfter: 10 * time.Millisecond, KeyOnly: true}, nil
}

// One worker must honor a KeyOnly delay as a fixed, non-growing timer so a
// pending candidate frees the worker for its sibling services.
func TestRunOne_SingleWorkerKeyOnlyRequeueIsFixed(t *testing.T) {
	e := NewEngine(testLogger())
	e.SetWorkers(1, 0)
	for i := 0; i < 3; i++ {
		e.reconcileOne(context.Background(), pendingApp{name: "app/kafka-1"})
		select {
		case <-e.nudge:
		case <-time.After(2 * time.Second):
			t.Fatalf("run %d: no requeue nudge", i)
		}
	}
	e.requeue.mu.Lock()
	defer e.requeue.mu.Unlock()
	if n := e.requeue.streak["app/kafka-1"]; n != 0 {
		t.Fatalf("streak = %d, want 0 (fixed delay, no backoff)", n)
	}
}

func TestAfterKeyKeepsOneTimerPerController(t *testing.T) {
	e := NewEngine(testLogger())
	fired := make(chan string, 2)
	e.afterKey("app/a", time.Hour, func() { fired <- "first" })
	e.afterKey("app/a", time.Millisecond, func() { fired <- "second" })
	select {
	case got := <-fired:
		if got != "second" {
			t.Fatalf("fired %q, want only the newest timer", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("newest timer never fired")
	}
	e.timerMu.Lock()
	defer e.timerMu.Unlock()
	if len(e.keyTimers) != 0 {
		t.Fatalf("pending timers = %d, want none left behind", len(e.keyTimers))
	}
}
