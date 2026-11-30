package application

import (
	"context"
	"slices"
	"testing"
)

func seedCommittedV1(h *spreadHarness) {
	h.svc.ReplicaNodes = []string{"", "n1"}
	for i, node := range []string{"", "n1"} {
		rt := newFakeRuntime(0)
		rt.seed(replicaContainerName("web", "img:v1", "", i), true)
		h.rts[node] = rt
	}
	h.svc.Image = "img:v2"
}

func TestSpreadCutoverFailedNodeKeepsOldReleaseEverywhere(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
	seedCommittedV1(h)
	h.rts["n1"].createErr = errBoom
	c := h.controller()
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the failing node's error")
	}
	v1 := []string{replicaContainerName("web", "img:v1", "", 0)}
	if got := h.rts[""].names(); !slices.Equal(got, v1) {
		t.Errorf("home containers = %v, want only the old release (new replica rolled back)", got)
	}
	if got := h.rts["n1"].names(); !slices.Equal(got, []string{replicaContainerName("web", "img:v1", "", 1)}) {
		t.Errorf("n1 containers = %v, want only the old release", got)
	}
	if len(h.commits) != 0 {
		t.Errorf("commits = %v, want none after a failed node", h.commits)
	}
}

func TestSpreadCutoverRetiresOldOnlyAfterEveryNodeReady(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
	seedCommittedV1(h)
	h.rts["n1"].createErr = errBoom
	c := h.controller()
	_, _ = c.Reconcile(context.Background())
	h.rts["n1"].createErr = nil
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	for i, node := range []string{"", "n1"} {
		want := []string{replicaContainerName("web", "img:v2", "", i)}
		if got := h.rts[node].names(); !slices.Equal(got, want) {
			t.Errorf("node %q containers = %v, want only the new release", node, got)
		}
	}
}

func TestSpreadCutoverStateSurvivesRebuild(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
	seedCommittedV1(h)
	state := NewSpreadCutoverState()
	with := func() *SpreadController {
		return h.controllerWith(func(d *SpreadDeps) { d.Cutover = state })
	}
	h.rts["n1"].createErr = errBoom
	_, _ = with().Reconcile(context.Background())
	h.rts["n1"].createErr = nil
	if _, err := with().Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if state.get("web") {
		t.Error("cutover still armed after every node proved the release")
	}
	if got := h.rts[""].names(); !slices.Equal(got, []string{replicaContainerName("web", "img:v2", "", 0)}) {
		t.Errorf("home containers = %v, want only the new release", got)
	}
}

func TestSpreadCutoverFirstDeployNotRolledBack(t *testing.T) {
	h := newSpreadHarness(spreadSvc(2), []string{"", "n1"})
	h.rts["n1"] = newFakeRuntime(0)
	h.rts["n1"].createErr = errBoom
	_, _ = h.controller().Reconcile(context.Background())
	if h.rts[""].count() != 1 {
		t.Errorf("home containers = %v, want the healthy first deploy kept", h.rts[""].names())
	}
}
