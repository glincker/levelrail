package application

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// After a Docker daemon restart the daemon may be unreachable for a while and
// then come back with every app container stopped. One engine pass must change
// nothing while it is down, then start every app and report each as Deployed.
func TestDaemonRestart_StoppedAppsAreBroughtBackAndReported(t *testing.T) {
	rt := newFakeRuntime(0)
	const apps = 6
	var ctrls []reconcile.Controller
	targets := map[string]string{}
	for i := range apps {
		name := fmt.Sprintf("app%d", i)
		desired := &store.DesiredService{Name: name, Image: "img:v1", Port: 80}
		target := ContainerName(name, desired.Image, "")
		targets[name] = target
		rt.seed(target, false)
		ctrls = append(ctrls, New(name, &fakeStore{svc: desired}, rt, WithRestartPolicy(func(context.Context) string { return "unless-stopped" })))
	}
	e := reconcile.NewEngine(slog.New(slog.NewTextHandler(io.Discard, nil)), ctrls...)

	rt.inspectErr = errors.New("Cannot connect to the Docker daemon")
	e.ReconcileAll(context.Background())
	for _, c := range ctrls {
		res, err := e.LastResult(c.Name())
		if err == nil {
			t.Errorf("%s: no error reported while the daemon is down", c.Name())
		}
		if cond := conditionOf(t, res); cond.Status != reconcile.ConditionFalse {
			t.Errorf("%s: condition %+v while down, want False", c.Name(), cond)
		}
	}
	if rt.startCalls+rt.createCalls+rt.removeCalls != 0 {
		t.Fatalf("mutations with the daemon down: start=%d create=%d remove=%d", rt.startCalls, rt.createCalls, rt.removeCalls)
	}

	rt.inspectErr = nil
	e.ReconcileAll(context.Background())
	for _, c := range ctrls {
		res, err := e.LastResult(c.Name())
		if err != nil {
			t.Errorf("%s: reconcile error after the daemon returned: %v", c.Name(), err)
		}
		if cond := conditionOf(t, res); cond.Status != reconcile.ConditionTrue || cond.Reason != "Deployed" {
			t.Errorf("%s: condition %+v, want True Deployed", c.Name(), cond)
		}
	}
	for name, target := range targets {
		st, err := rt.InspectByName(context.Background(), target)
		if err != nil || st == nil || !st.Running {
			t.Errorf("%s: container not running after the pass (%v)", name, err)
		}
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: stopped containers are started, not rebuilt", rt.createCalls)
	}
	if rt.startCalls != apps {
		t.Errorf("startCalls = %d, want %d", rt.startCalls, apps)
	}

	// A second pass is steady state: nothing is started again.
	e.ReconcileAll(context.Background())
	if rt.startCalls != apps {
		t.Errorf("startCalls after steady pass = %d, want %d", rt.startCalls, apps)
	}
}
