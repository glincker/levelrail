package application

import (
	"context"
	"strings"
	"testing"
)

func servingCalls(f *fakeRollouts, image string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, image+"|serving|") {
			n++
		}
	}
	return n
}

func TestSpreadRecordsOneRolloutState(t *testing.T) {
	h := newSpreadHarness(spreadSvc(3), []string{"", "n1", "n2"})
	c := h.controller()
	h.rts["n1"] = newFakeRuntime(0)
	h.rts["n1"].createErr = errBoom
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the failing node's error")
	}
	if got := servingCalls(h.rollouts, "img:v1"); got != 0 {
		t.Fatalf("serving writes while n1 fails = %d, want 0", got)
	}
	if len(h.rollouts.failed) != 1 {
		t.Fatalf("failure writes = %v, want exactly one", h.rollouts.failed)
	}
	h.rts["n1"].createErr = nil
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := servingCalls(h.rollouts, "img:v1"); got != 1 {
		t.Fatalf("serving writes after recovery = %d, want 1", got)
	}
	if len(h.rollouts.calls) != 1 || len(h.rollouts.failed) != 1 {
		t.Fatalf("calls=%v failed=%v, want one failure then one serving", h.rollouts.calls, h.rollouts.failed)
	}
}

func TestSpreadRolloutServingWhenAllReady(t *testing.T) {
	h := newSpreadHarness(spreadSvc(3), []string{"", "n1", "n2"})
	if _, err := h.controller().Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := servingCalls(h.rollouts, "img:v1"); got != 1 || len(h.rollouts.calls) != 1 || len(h.rollouts.failed) != 0 {
		t.Fatalf("calls=%v failed=%v, want one serving write", h.rollouts.calls, h.rollouts.failed)
	}
}

func TestSpreadRolloutPartialFailureKeepsPreviousServing(t *testing.T) {
	h := newSpreadHarness(spreadSvc(3), []string{"", "n1", "n2"})
	c := h.controller()
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	h.svc.Image = "img:v2"
	h.rts["n2"].createErr = errBoom
	_, _ = c.Reconcile(context.Background())
	if got := servingCalls(h.rollouts, "img:v2"); got != 0 {
		t.Fatalf("serving writes for v2 = %d, want 0 while n2 fails", got)
	}
	if got := servingCalls(h.rollouts, "img:v1"); got != 1 || len(h.rollouts.calls) != 1 {
		t.Fatalf("calls=%v, want only the earlier v1 serving write", h.rollouts.calls)
	}
	if len(h.rollouts.failed) != 1 || !strings.HasPrefix(h.rollouts.failed[0], "img:v2|") {
		t.Fatalf("failed=%v, want one failure for v2", h.rollouts.failed)
	}
}
