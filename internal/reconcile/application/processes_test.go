package application

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type releaseRuntime struct {
	*fakeRuntime
	exit int
	runs int
}

func (r *releaseRuntime) RunToCompletion(context.Context, docker.ContainerSpec, int) (docker.RunOutcome, error) {
	r.runs++
	return docker.RunOutcome{ExitCode: r.exit, Output: "migrate", OutputCaptured: true}, nil
}

func processFixture(t *testing.T) (*store.DB, *releaseRuntime) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000}); err != nil {
		t.Fatalf("save: %v", err)
	}
	return db, &releaseRuntime{fakeRuntime: newFakeRuntime(49152)}
}

func deployWithProcesses(t *testing.T, db *store.DB, image string) {
	t.Helper()
	ctx := context.Background()
	procs := map[string]appspec.Process{
		"release": {Command: []string{"migrate"}},
		"worker":  {Command: []string{"work"}},
	}
	if err := db.SaveServiceProcesses(ctx, "shop", image, procs); err != nil {
		t.Fatalf("save processes: %v", err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: image, Port: 3000}); err != nil {
		t.Fatalf("save: %v", err)
	}
}

func containerNames(t *testing.T, rt *releaseRuntime, prefix string) []string {
	t.Helper()
	all, err := rt.ListByPrefix(context.Background(), prefix)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var out []string
	for _, c := range all {
		out = append(out, c.Name)
	}
	return out
}

func TestReleaseFailureKeepsOldReleaseAndIsNotRetried(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	ctrl := New("shop", db, rt)
	if _, err := ctrl.Reconcile(ctx); err != nil {
		t.Fatalf("first pass: %v", err)
	}
	before := containerNames(t, rt, "shop-")

	rt.exit = 1
	deployWithProcesses(t, db, "shop:v2")
	for range 2 {
		res, err := ctrl.Reconcile(ctx)
		if err == nil || isReady(res) || res.Conditions[0].Reason != reasonReleaseFailed {
			t.Fatalf("result = %+v, err = %v, want release failure", res, err)
		}
	}
	if rt.runs != 1 {
		t.Fatalf("release runs = %d, want 1", rt.runs)
	}
	after := containerNames(t, rt, "shop-")
	if strings.Join(after, ",") != strings.Join(before, ",") {
		t.Fatalf("web containers = %v, want unchanged %v", after, before)
	}
	if w := containerNames(t, rt, "shop"+processSep); len(w) != 0 {
		t.Fatalf("workers = %v, want none", w)
	}
}

func TestReleaseSucceedsOnceAndWorkersRestart(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	deployWithProcesses(t, db, "shop:v2")
	for range 2 {
		if _, err := New("shop", db, rt).Reconcile(ctx); err != nil {
			t.Fatalf("pass: %v", err)
		}
	}
	workers := containerNames(t, rt, "shop"+processSep+"worker-")
	if rt.runs != 1 || len(workers) != 1 {
		t.Fatalf("runs = %d, workers = %v", rt.runs, workers)
	}
	if svc, ok := ParseContainerName(workers[0]); !ok || svc != "shop" {
		t.Fatalf("worker owner = %q %v", svc, ok)
	}
	state, err := rt.InspectByName(ctx, workers[0])
	if err != nil || state == nil {
		t.Fatalf("inspect: %v", err)
	}
	if err := rt.Stop(ctx, state.ID, 0); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if _, err := New("shop", db, rt).Reconcile(ctx); err != nil {
		t.Fatalf("restart pass: %v", err)
	}
	if state, err = rt.InspectByName(ctx, workers[0]); err != nil || state == nil || !state.Running {
		t.Fatalf("worker not restarted: %+v %v", state, err)
	}
	if err := New("shop", db, rt).Teardown(ctx); err != nil {
		t.Fatalf("teardown: %v", err)
	}
	if left := containerNames(t, rt, "shop"+processSep); len(left) != 0 {
		t.Fatalf("left = %v", left)
	}
}

func TestReleaseInterruptedByRestartFailsClosed(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	deployWithProcesses(t, db, "shop:v2")
	if _, err := db.ClaimReleaseRun(ctx, "shop", "shop:v2", "previous-boot"); err != nil {
		t.Fatalf("claim: %v", err)
	}
	res, err := New("shop", db, rt).Reconcile(ctx)
	if err == nil || res.Conditions[0].Reason != reasonReleaseFailed || rt.runs != 0 {
		t.Fatalf("result = %+v, err = %v, runs = %d", res, err, rt.runs)
	}
	if ok, err := db.DeleteFailedReleaseRun(ctx, "shop", "shop:v2"); err != nil || !ok {
		t.Fatalf("retry: %v %v", ok, err)
	}
	if _, err := New("shop", db, rt).Reconcile(ctx); err != nil || rt.runs != 1 {
		t.Fatalf("after retry: %v, runs = %d", err, rt.runs)
	}
}

func TestReleaseNeverRunsOnAPreviouslyServedImage(t *testing.T) {
	ctx := context.Background()
	db, _ := processFixture(t)
	built := store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000, ImageID: "sha256:a", ImageIDRef: "shop:v1"}
	if err := db.SaveDesiredService(ctx, built); err != nil {
		t.Fatalf("save: %v", err)
	}
	procs := map[string]appspec.Process{"release": {Command: []string{"migrate"}}}
	next := store.DesiredService{Name: "shop", Image: "shop:v2", Port: 3000, ProcessUpdate: &procs}
	if err := db.SaveDesiredService(ctx, next); err != nil {
		t.Fatalf("save v2: %v", err)
	}
	run, err := db.GetReleaseRun(ctx, "shop", NameImage(built))
	if err != nil || run == nil || run.Status != store.ReleaseSkipped {
		t.Fatalf("old release run = %+v, %v, want skipped", run, err)
	}
	stale := next
	stale.Image, stale.CheckRev, stale.Rev = "shop:v0", true, -1
	none := map[string]appspec.Process{}
	stale.ProcessUpdate = &none
	if err := db.SaveDesiredService(ctx, stale); err == nil {
		t.Fatal("stale save succeeded")
	}
	if got, err := db.GetServiceProcesses(ctx, "shop"); err != nil || len(got) != 1 {
		t.Fatalf("processes after refused save = %v, %v", got, err)
	}
}

func TestRunningReleaseContainerBlocksAfterCrash(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	deployWithProcesses(t, db, "shop:v2")
	if _, err := db.ClaimReleaseRun(ctx, "shop", "shop:v2", "previous-boot"); err != nil {
		t.Fatalf("claim: %v", err)
	}
	id, err := rt.Create(ctx, docker.ContainerSpec{Name: "shop" + processSep + "release", Image: "shop:v2"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := rt.Start(ctx, id); err != nil {
		t.Fatalf("start: %v", err)
	}
	ctrl := New("shop", db, rt)
	res, err := ctrl.Reconcile(ctx)
	if err == nil || res.Conditions[0].Reason != reasonReleaseRunning || rt.runs != 0 {
		t.Fatalf("result = %+v, err = %v, runs = %d", res, err, rt.runs)
	}
	if err := ctrl.removeWorkers(ctx, nil); err != nil {
		t.Fatalf("remove workers: %v", err)
	}
	if left := containerNames(t, rt, "shop"+processSep+"release"); len(left) != 1 {
		t.Fatalf("release container = %v, want kept", left)
	}
}

func TestOldWorkersStayUntilNewOnesSettle(t *testing.T) {
	ctx := context.Background()
	db, rt := processFixture(t)
	deployWithProcesses(t, db, "shop:v2")
	settle := WithWorkerStableAfter(func(context.Context) time.Duration { return time.Hour })
	prefix := "shop" + processSep + "worker-"
	if _, err := New("shop", db, rt, settle).Reconcile(ctx); err != nil {
		t.Fatalf("v2: %v", err)
	}
	deployWithProcesses(t, db, "shop:v3")
	for range 2 {
		if _, err := New("shop", db, rt, settle).Reconcile(ctx); err != nil {
			t.Fatalf("v3: %v", err)
		}
	}
	workers := containerNames(t, rt, prefix)
	if len(workers) != 2 {
		t.Fatalf("workers = %v, want old and new", workers)
	}
	for _, name := range workers {
		rt.mu.Lock()
		rt.exitStates[name] = &docker.ExitState{Running: true, StartedAt: time.Now().Add(-2 * time.Hour)}
		rt.mu.Unlock()
	}
	if _, err := New("shop", db, rt, settle).Reconcile(ctx); err != nil {
		t.Fatalf("settled pass: %v", err)
	}
	if workers = containerNames(t, rt, prefix); len(workers) != 1 {
		t.Fatalf("workers = %v, want only the new one", workers)
	}
}

type cancelRuntime struct {
	*releaseRuntime
	cancel context.CancelFunc
}

func (r *cancelRuntime) RunToCompletion(ctx context.Context, _ docker.ContainerSpec, _ int) (docker.RunOutcome, error) {
	r.cancel()
	return docker.RunOutcome{}, ctx.Err()
}

func TestCanceledReleaseIsRecordedFailed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, rt := processFixture(t)
	deployWithProcesses(t, db, "shop:v2")
	_, _ = New("shop", db, &cancelRuntime{releaseRuntime: rt, cancel: cancel}).Reconcile(ctx)
	run, err := db.GetReleaseRun(context.Background(), "shop", "shop:v2")
	if err != nil || run == nil || run.Status != store.ReleaseFailed {
		t.Fatalf("run = %+v, %v, want failed", run, err)
	}
}

func TestRedactTailRedactsBeforeCutting(t *testing.T) {
	secret := []string{"hunter2secret"}
	if got := redactTail("aaaa hunter2secret bb", secret, 13, 5); strings.Contains(got, "secret") {
		t.Fatalf("leaked: %q", got)
	}
	if got := redactTail(docker.OutputTruncatedMarker+"er2secret tail of output", secret, 13, 100); strings.Contains(got, "secret") {
		t.Fatalf("leaked partial: %q", got)
	}
}
