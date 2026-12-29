package application

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/docker/simdocker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/rolloutpolicy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	walkReplicas = 3
	// walkMaxSteps only guards against a walk that never runs out of calls.
	walkMaxSteps = 500
)

// walkDeploy brings v1 up on a fresh daemon and returns the desired v2 rollout.
func walkDeploy(t *testing.T, rt *simdocker.Runtime, svc, strategy string) *store.DesiredService {
	t.Helper()
	v1 := &store.DesiredService{Name: svc, Image: "img:v1", Port: 80, Replicas: walkReplicas, Strategy: strategy}
	walkPass(t, rt, v1)
	v2 := *v1
	v2.Image = "img:v2"
	return &v2
}

// walkPass runs one pass on a new controller, as after a restart, and requires Ready.
func walkPass(t *testing.T, rt *simdocker.Runtime, desired *store.DesiredService) {
	t.Helper()
	res, err := New(desired.Name, &fakeStore{svc: desired}, rt).Reconcile(context.Background())
	if err != nil {
		t.Fatalf("pass for %s: %v; calls = %v", desired.Image, err, rt.Calls())
	}
	if cond := conditionOf(t, res); cond.Status != reconcile.ConditionTrue {
		t.Fatalf("pass for %s: condition = %+v, want True; calls = %v", desired.Image, cond, rt.Calls())
	}
}

func walkRunning(all []docker.ContainerState) int {
	n := 0
	for _, cs := range all {
		if cs.Running {
			n++
		}
	}
	return n
}

func walkAssertConverged(t *testing.T, rt *simdocker.Runtime, desired *store.DesiredService) {
	t.Helper()
	var want, got []string
	for i := range walkReplicas {
		want = append(want, replicaContainerName(desired.Name, NameImage(*desired), desired.RestartNonce, i))
	}
	all := rt.Containers()
	for _, cs := range all {
		got = append(got, cs.Name)
	}
	slices.Sort(want)
	if !slices.Equal(got, want) || walkRunning(all) != walkReplicas {
		t.Fatalf("containers = %v (%d running), want %v all running; calls = %v", got, walkRunning(all), want, rt.Calls())
	}
}

// A control plane that dies at any daemon call of a rolling deploy, with that
// call applied or not, keeps the service at full strength, and the first pass
// after the restart finishes the rollout.
func TestRollingDeploy_StopAtEveryCall_NextPassFinishes(t *testing.T) {
	policy := rolloutpolicy.Resolve(rolloutpolicy.Policy{}, rolloutpolicy.OSEnv, walkReplicas)
	floor := max(policy.MinAvailable, walkReplicas-policy.MaxUnavailable)
	walkStrategy(t, strategyRolling, "roll", floor, walkReplicas+policy.MaxSurge)
}

// Recreate has downtime by design, so only the container count is bounded.
func TestRecreateDeploy_StopAtEveryCall_NextPassFinishes(t *testing.T) {
	walkStrategy(t, strategyRecreate, "rec", 0, walkReplicas)
}

// Blue-green keeps the whole old set serving until the new one is proven.
func TestBlueGreenDeploy_StopAtEveryCall_NextPassFinishes(t *testing.T) {
	walkStrategy(t, strategyBlueGreen, "bg", walkReplicas, 2*walkReplicas)
}

// walkStrategy stops a v2 rollout at each daemon call in turn, holding at least
// floor running and at most ceiling containers, then requires it to finish.
func walkStrategy(t *testing.T, strategy, prefix string, floor, ceiling int) {
	t.Helper()
	srv := alwaysHealthy()
	defer srv.Close()
	port := serverPort(t, srv)

	for _, mode := range []struct {
		name, prefix string
		arm          func(*simdocker.Runtime, int)
	}{
		{"call never applied", "walkbefore", (*simdocker.Runtime).StopBefore},
		{"answer lost", "walkafter", (*simdocker.Runtime).StopAfter},
	} {
		t.Run(mode.name, func(t *testing.T) {
			for step := 1; ; step++ {
				if step > walkMaxSteps {
					t.Fatalf("rollout still making calls after %d steps", walkMaxSteps)
				}
				// Rollout progress is process wide and keyed by name, so each walk gets its own.
				svc := fmt.Sprintf("%s%s%d", prefix, mode.prefix, step)
				rt := simdocker.New(simdocker.WithHostPort(port))
				v2 := walkDeploy(t, rt, svc, strategy)
				stopAt := len(rt.Calls()) + step
				mode.arm(rt, stopAt)

				// The interrupted pass may fail any way it likes.
				_, _ = New(svc, &fakeStore{svc: v2}, rt).Reconcile(context.Background())
				if !rt.Stopped() {
					walkAssertConverged(t, rt, v2)
					if step == 1 {
						t.Fatal("the rollout made no daemon calls, so nothing was walked")
					}
					return
				}
				at := rt.Calls()[stopAt-1]
				all := rt.Containers()
				if n := walkRunning(all); n < floor || len(all) > ceiling {
					t.Fatalf("step %d (stopped at %s): %d running of %d containers, want at least %d running and at most %d containers",
						step, at, n, len(all), floor, ceiling)
				}

				rt.Resume()
				walkPass(t, rt, v2)
				walkAssertConverged(t, rt, v2)

				settled := len(rt.Calls())
				walkPass(t, rt, v2)
				for _, c := range rt.Calls()[settled:] {
					switch c.Method {
					case "Create", "Start", "Stop", "Remove":
						t.Fatalf("step %d: pass after convergence called %s", step, c)
					}
				}
			}
		})
	}
}
