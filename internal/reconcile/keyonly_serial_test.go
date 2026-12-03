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
