package application

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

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
