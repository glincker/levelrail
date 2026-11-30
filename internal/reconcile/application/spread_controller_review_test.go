package application

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSpreadMovedHomeNodeWaitsForRetryWindow(t *testing.T) {
	svc := spreadSvc(2)
	svc.NodeID = "H"
	svc.ReplicaNodes = []string{"B", "B"}
	h := newSpreadHarness(svc, []string{"B", "B"})
	if _, err := h.controller().Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, built := h.builds["H"]; built {
		t.Fatalf("builds = %v, want the moved-away home node left to the retry wait", h.builds)
	}
}

func TestSpreadSkipsStaleNodeWithoutNodeRow(t *testing.T) {
	svc := spreadSvc(2)
	svc.ReplicaNodes = []string{"", "B"}
	h := newSpreadHarness(svc, []string{"", "E"})
	tracked := map[string]bool{}
	c := h.controllerWith(func(d *SpreadDeps) {
		d.Track = func(n string) error { tracked[n] = true; return nil }
		d.KnownNode = func(n string) bool { return n != "B" }
	})
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tracked["B"] {
		t.Errorf("tracked = %v, want a deleted node never tracked", tracked)
	}
	if _, built := h.builds["B"]; built {
		t.Errorf("builds = %v, want no build for a node with no row", h.builds)
	}
}

func TestSpreadRequeuesForWaitingCleanupRows(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), nil)
	c := h.controllerWith(func(d *SpreadDeps) { d.NextRetry = func() time.Duration { return 30 * time.Second } })
	res, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.RequeueAfter != 30*time.Second {
		t.Errorf("RequeueAfter = %v, want 30s so event-driven mode wakes for the retry", res.RequeueAfter)
	}
}

func hookSpreadHarness() *spreadHarness {
	svc := spreadSvc(2)
	svc.Hooks = &store.ServiceHooks{PostDeploy: "echo done"}
	h := newSpreadHarness(svc, []string{"", "B"})
	h.rts[""] = newFakeRuntime(0)
	h.rts["B"] = newFakeRuntime(0)
	return h
}

func TestSpreadHookOwedSurvivesFailedCommit(t *testing.T) {
	h := hookSpreadHarness()
	state := NewSpreadHookState()
	fail := true
	edit := func(d *SpreadDeps) {
		d.Hooks = state
		d.Commit = func(_ context.Context, _ string, nodes []string) error {
			if fail {
				return errBoom
			}
			h.commits = append(h.commits, nodes)
			return nil
		}
	}
	_, _ = h.controllerWith(edit).Reconcile(context.Background())
	fail = false
	if _, err := h.controllerWith(edit).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(h.rts[""].execCalls); n != 1 {
		t.Errorf("hook ran %d times after a failed then successful commit, want 1", n)
	}
}
