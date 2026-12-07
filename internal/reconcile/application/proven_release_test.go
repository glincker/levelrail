package application

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type provenRecorder struct {
	fakeGateRecorder
	proven string
}

func (p *provenRecorder) SetProvenRelease(_ context.Context, _, fp string) error {
	p.proven = fp
	return nil
}

func (p *provenRecorder) ProvenRelease(context.Context, string) (string, error) { return p.proven, nil }

type wokeAt struct{ at time.Time }

func (w wokeAt) GetAppSleep(context.Context, string) (store.AppSleep, error) {
	return store.AppSleep{ServiceName: "web", IdleMinutes: 5, Since: w.at}, nil
}

func TestWake_ProvenReleaseSkipsStabilityWindow(t *testing.T) {
	const window = 400 * time.Millisecond
	srv := alwaysHealthy()
	defer srv.Close()
	rec := &provenRecorder{}

	run := func(image string, env map[string]string, woke bool) time.Duration {
		t.Helper()
		desired := gateDesired()
		desired.Image, desired.Env = image, env
		rt := newFakeRuntime(serverPort(t, srv))
		rt.setExitState(ContainerName("web", image, ""), &docker.ExitState{Running: true})
		opts := []Option{WithStabilityGate(gateDefaultsFor(window), nil), WithGateRecorder(rec), WithGateTick(10 * time.Millisecond), WithReadyBudget(2 * time.Second)}
		if woke {
			opts = append(opts, WithWakeProbe(wokeAt{time.Now()}, time.Millisecond))
		}
		start := time.Now()
		if _, err := New("web", &fakeStore{svc: desired}, rt, opts...).Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		return time.Since(start)
	}

	if got := run("img:v1", nil, true); got < window {
		t.Fatalf("never proven release took %v, want the %v window", got, window)
	}
	if got := run("img:v1", nil, true); got >= window {
		t.Fatalf("wake of proven release took %v, want no window", got)
	}
	if got := run("img:v1", nil, false); got < window {
		t.Fatalf("recreate without a wake took %v, want the window", got)
	}
	if got := run("img:v1", map[string]string{"A": "1"}, true); got < window {
		t.Fatalf("wake with changed config took %v, want the window", got)
	}
	if got := run("img:v2", nil, true); got < window {
		t.Fatalf("wake of a new image took %v, want the window", got)
	}
}

func TestWake_CrashAfterWakeDistrustsRelease(t *testing.T) {
	rec := &provenRecorder{proven: "x"}
	c := New("web", &fakeStore{svc: gateDesired()}, newFakeRuntime(0), WithGateRecorder(rec), WithWakeProbe(wokeAt{time.Now()}, time.Millisecond))
	c.distrustWokenRelease(context.Background(), gateDesired())
	if rec.proven != "!x" {
		t.Fatalf("proven = %q, want the fast path withdrawn after a crash inside the wake window", rec.proven)
	}
}

func gateDefaultsFor(window time.Duration) deploysafety.Effective {
	return deploysafety.Effective{SuccessThreshold: 1, StableWindow: window}
}

type countingDeploys struct{ n int }

func (d *countingDeploys) RecordDeploy(context.Context, string, time.Time) error {
	d.n++
	return nil
}

func TestWake_ReleasedImageRunsNoDeploySteps(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	rec := &provenRecorder{}
	deploys := &countingDeploys{}

	run := func(image string, woke bool) (execs, events int) {
		t.Helper()
		desired := gateDesired()
		desired.Image = image
		desired.Hooks = &store.ServiceHooks{PreDeploy: "migrate", PostDeploy: "notify"}
		rt := newFakeRuntime(serverPort(t, srv))
		rt.setExitState(ContainerName("web", image, ""), &docker.ExitState{Running: true})
		opts := []Option{WithStabilityGate(gateDefaultsFor(0), nil), WithGateRecorder(rec), WithDeployRecorder(deploys), WithReadyBudget(2 * time.Second)}
		if woke {
			opts = append(opts, WithWakeProbe(wokeAt{time.Now()}, time.Millisecond))
		}
		before := len(rec.events)
		if _, err := New("web", &fakeStore{svc: desired}, rt, opts...).Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		return len(rt.execCalls), len(rec.events) - before
	}

	if execs, _ := run("img:v1", true); execs != 2 {
		t.Fatalf("never released image ran %d hooks, want pre and post", execs)
	}
	deploys.n = 0
	if execs, events := run("img:v1", true); execs != 0 || events != 0 || deploys.n != 0 {
		t.Fatalf("wake ran %d hooks, wrote %d gate events and %d deploy records, want none", execs, events, deploys.n)
	}
	rec.proven = distrusted + rec.proven
	if execs, _ := run("img:v1", true); execs != 0 {
		t.Fatalf("wake after a distrusted wake ran %d hooks, want none", execs)
	}
	if execs, _ := run("img:v2", true); execs != 2 {
		t.Fatalf("new image ran %d hooks, want pre and post", execs)
	}
}
