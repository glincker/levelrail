package application

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Docker reports a restarting container as running while it has no ports, which must still read as an exit.
func TestController_Reconcile_RestartingBeforePortBind_ReportsExitedDuringReadiness(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{
		Name: "web", Image: "img:v1", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 50 * time.Millisecond}},
	}
	rt.setExitState(ContainerName("web", desired.Image, ""), &docker.ExitState{Running: true, Restarting: true})

	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second))
	result, err := c.Reconcile(context.Background())
	if err == nil {
		t.Fatal("Reconcile() error = nil, want the exit surfaced")
	}
	if cond := conditionOf(t, result); cond.Reason != "ExitedDuringReadiness" {
		t.Errorf("condition = %+v, want Reason=ExitedDuringReadiness", cond)
	}
}
