package application

import (
	"context"
	"path/filepath"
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
		desired := gateDesiredTolerant()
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
	c := New("web", &fakeStore{svc: gateDesiredTolerant()}, newFakeRuntime(0), WithGateRecorder(rec), WithWakeProbe(wokeAt{time.Now()}, time.Millisecond))
	c.forgetOnRestart(context.Background(), gateDesiredTolerant())
	if rec.proven != "" {
		t.Fatalf("proven = %q, want trust withdrawn after a crash inside the wake window", rec.proven)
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
		desired := gateDesiredTolerant()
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
		return hookRuns(rt), len(rec.events) - before
	}

	if execs, _ := run("img:v1", true); execs != 2 {
		t.Fatalf("never released image ran %d hooks, want pre and post", execs)
	}
	deploys.n = 0
	if execs, events := run("img:v1", true); execs != 0 || events != 0 || deploys.n != 0 {
		t.Fatalf("wake ran %d hooks, wrote %d gate events and %d deploy records, want none", execs, events, deploys.n)
	}
	rec.proven = ""
	if execs, events := run("img:v1", true); execs != 2 || events == 0 {
		t.Fatalf("wake of a distrusted release ran %d hooks and wrote %d events, want a normal deploy", execs, events)
	}
	if execs, _ := run("img:v2", true); execs != 2 {
		t.Fatalf("new image ran %d hooks, want pre and post", execs)
	}
}

func TestWake_OnlyAnUnchangedReleaseIsTrusted(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	rec := &provenRecorder{}
	shared := &fakeProjectEnvStore{vars: map[string]map[string]string{"p1": {"URL": "a"}}}
	rev := int64(1)
	hookExit := 0

	run := func() int {
		t.Helper()
		desired := gateDesiredTolerant()
		desired.ProjectID, desired.Rev = "p1", rev
		desired.Hooks = &store.ServiceHooks{PreDeploy: "migrate", PostDeploy: "notify"}
		rt := newFakeRuntime(serverPort(t, srv))
		rt.setExitState(ContainerName("web", desired.Image, ""), &docker.ExitState{Running: true})
		if hookExit != 0 {
			desired.Hooks.PreDeploy, rt.execExitCode = "", hookExit
		}
		_, err := New("web", &fakeStore{svc: desired}, rt, WithStabilityGate(gateDefaultsFor(0), nil), WithGateRecorder(rec),
			WithProjectEnv(shared), WithReadyBudget(2*time.Second), WithWakeProbe(wokeAt{time.Now()}, time.Millisecond)).Reconcile(context.Background())
		if (err != nil) != (hookExit != 0) {
			t.Fatalf("Reconcile() error = %v", err)
		}
		return hookRuns(rt)
	}

	run()
	if got := run(); got != 0 {
		t.Fatalf("unchanged wake ran %d hooks, want none", got)
	}
	shared.vars["p1"]["URL"] = "b"
	if got := run(); got != 2 {
		t.Fatalf("wake with a changed shared var ran %d hooks, want a deploy", got)
	}
	rev++
	if got := run(); got != 2 {
		t.Fatalf("redeploy of an unchanged spec ran %d hooks, want a deploy", got)
	}
	before := rec.proven
	if before == "" || before[:1] == pendingMark {
		t.Fatalf("proven = %q, want a trusted mark", before)
	}
	rev++
	hookExit = 1
	run()
	if len(rec.proven) == 0 || rec.proven[:1] != pendingMark {
		t.Fatalf("proven = %q, want pending while the post-deploy hook has not succeeded", rec.proven)
	}
}

func TestWake_ResumeKeepsRevision(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	defer func() { _ = db.Close() }()
	svc := store.DesiredService{Name: "web", Image: "img:v1"}
	rev := func() int64 {
		t.Helper()
		got, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatalf("GetDesiredService() error = %v", err)
		}
		return got.Rev
	}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	slept := rev()
	for _, suspended := range []bool{true, false} {
		if err := db.UpdateServiceSuspended(ctx, "web", suspended); err != nil {
			t.Fatalf("UpdateServiceSuspended() error = %v", err)
		}
	}
	if got := rev(); got != slept {
		t.Fatalf("sleep and wake moved rev %d to %d", slept, got)
	}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	if got := rev(); got == slept {
		t.Fatalf("a redeploy kept rev %d, want it bumped", got)
	}
}

// hookRuns counts deploy step execs only: the port mismatch watcher also execs
// read-only socket table reads during a readiness wait whenever a probe tick lands.
func hookRuns(rt *fakeRuntime) int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	n := 0
	for _, c := range rt.execCalls {
		if len(c.cmd) != 2 || c.cmd[0] != "cat" {
			n++
		}
	}
	return n
}
