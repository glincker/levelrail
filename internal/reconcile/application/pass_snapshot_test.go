package application

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// batchRuntime is fakeRuntime plus docker.BatchInspector.
type batchRuntime struct {
	*fakeRuntime
	batches int
}

func (r *batchRuntime) InspectManyByName(_ context.Context, names []string) (map[string]*docker.ContainerState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.batches++
	out := make(map[string]*docker.ContainerState, len(names))
	for _, n := range names {
		out[n] = nil
		if cs, ok := r.containers[n]; ok {
			cp := *cs
			out[n] = &cp
		}
	}
	return out, nil
}

func runningDesired(name string) *store.DesiredService {
	return &store.DesiredService{Name: name, Image: "img:v1", Port: 80}
}

func suspendedDesired(name string) *store.DesiredService {
	return &store.DesiredService{Name: name, Image: "img:v1", Port: 80, Suspended: true}
}

func TestPassSnapshot_SuspendedApps_ShareOneListing(t *testing.T) {
	rt := newFakeRuntime(0)
	snap := NewPassSnapshot(time.Minute)
	for i := 0; i < 20; i++ {
		name := fmt.Sprintf("app%02d", i)
		c := New(name, &fakeStore{svc: suspendedDesired(name)}, rt, WithPassSnapshot(snap, "local"))
		result, err := c.Reconcile(context.Background())
		if err != nil {
			t.Fatalf("%s: Reconcile() error = %v", name, err)
		}
		if cond := conditionOf(t, result); cond.Reason != "Suspended" {
			t.Fatalf("%s: reason = %q, want Suspended", name, cond.Reason)
		}
	}
	if rt.listCalls != 1 {
		t.Errorf("ListByPrefix calls for 20 stopped apps = %d, want 1 shared listing", rt.listCalls)
	}
}

func TestPassSnapshot_SuspendedApp_StillRemovesItsContainersAndOnlyThose(t *testing.T) {
	rt := newFakeRuntime(0)
	mine := ContainerName("web", "img:v1", "")
	sibling := ContainerName("web-worker", "img:v1", "")
	rt.seed(mine, true)
	rt.seed(sibling, true)

	snap := NewPassSnapshot(time.Minute)
	c := New("web", &fakeStore{svc: suspendedDesired("web")}, rt, WithPassSnapshot(snap, "local"))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	names := rt.names()
	if len(names) != 1 || names[0] != sibling {
		t.Errorf("containers after suspending web = %v, want only %s left", names, sibling)
	}
}

func TestPassSnapshot_StoppedAppStaysStoppedAcrossPasses(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.seed(ContainerName("web", "img:v1", ""), true)
	st := &fakeStore{svc: suspendedDesired("web")}

	for pass := 1; pass <= 3; pass++ {
		snap := NewPassSnapshot(time.Minute)
		c := New("web", st, rt, WithPassSnapshot(snap, "local"))
		result, err := c.Reconcile(context.Background())
		if err != nil {
			t.Fatalf("pass %d: Reconcile() error = %v", pass, err)
		}
		if cond := conditionOf(t, result); cond.Status != reconcile.ConditionUnknown || cond.Reason != "Suspended" {
			t.Errorf("pass %d: condition = %+v, want Unknown/Suspended", pass, cond)
		}
		if names := rt.names(); len(names) != 0 {
			t.Errorf("pass %d: containers = %v, want none", pass, names)
		}
	}
	if rt.createCalls != 0 || rt.startCalls != 0 {
		t.Errorf("a stopped app must never be created or started, got create=%d start=%d", rt.createCalls, rt.startCalls)
	}
}

func TestPassSnapshot_NextPassCatchesContainerStartedWithoutAnEvent(t *testing.T) {
	rt := newFakeRuntime(0)
	st := &fakeStore{svc: suspendedDesired("web")}

	first := New("web", st, rt, WithPassSnapshot(NewPassSnapshot(time.Minute), "local"))
	if _, err := first.Reconcile(context.Background()); err != nil {
		t.Fatalf("first pass error = %v", err)
	}

	rt.seed(ContainerName("web", "img:v1", ""), true)

	second := New("web", st, rt, WithPassSnapshot(NewPassSnapshot(time.Minute), "local"))
	if _, err := second.Reconcile(context.Background()); err != nil {
		t.Fatalf("second pass error = %v", err)
	}
	if names := rt.names(); len(names) != 0 {
		t.Errorf("containers after the resync pass = %v, want the stray container removed", names)
	}
}

func TestPassSnapshot_DriftedAppIsStillCorrected(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	rt := newFakeRuntime(serverPort(t, srv))
	oldTarget := ContainerName("web", "img:v1", "")
	rt.seed(oldTarget, true)

	desired := &store.DesiredService{
		Name: "web", Image: "img:v2", Port: 80,
		Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/healthz", Interval: 10 * time.Millisecond, Timeout: 200 * time.Millisecond}},
	}
	snap := NewPassSnapshot(time.Minute)
	c := New("web", &fakeStore{svc: desired}, rt, WithReadyBudget(2*time.Second), WithPassSnapshot(snap, "local"))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	newTarget := ContainerName("web", "img:v2", "")
	names := rt.names()
	if len(names) != 1 || names[0] != newTarget {
		t.Errorf("containers after drift correction = %v, want exactly [%s]", names, newTarget)
	}
}

func TestPassSnapshot_CrashedContainerIsRestartedWhileSnapshotIsWarm(t *testing.T) {
	rt := newFakeRuntime(0)
	desired := &store.DesiredService{Name: "web", Image: "img:v1", Port: 80}
	target := ContainerName("web", desired.Image, "")
	rt.seed(target, false)

	snap := NewPassSnapshot(time.Minute)
	if _, err := snap.ListByPrefix(context.Background(), "local", rt, ""); err != nil {
		t.Fatalf("warming the snapshot: %v", err)
	}
	c := New("web", &fakeStore{svc: desired}, rt, WithPassSnapshot(snap, "local"))
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Status != reconcile.ConditionTrue {
		t.Errorf("condition = %+v, want True after the restart", cond)
	}
	if cs, _ := rt.InspectByName(context.Background(), target); cs == nil || !cs.Running {
		t.Errorf("crashed container was not restarted: %+v", cs)
	}
}

func TestPassSnapshot_InvalidatedByMutationAndByAge(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.seed("web-a", true)
	snap := NewPassSnapshot(time.Minute)
	now := time.Now()
	snap.now = func() time.Time { return now }
	ctx := context.Background()

	list := func() int {
		t.Helper()
		got, err := snap.ListByPrefix(ctx, "local", rt, "web-")
		if err != nil {
			t.Fatalf("ListByPrefix: %v", err)
		}
		return len(got)
	}
	if n := list(); n != 1 {
		t.Fatalf("first listing = %d containers, want 1", n)
	}
	rt.seed("web-b", true)
	if n := list(); n != 1 || snap.Lists() != 1 {
		t.Errorf("warm listing = %d containers after %d fetches, want the cached 1 after 1", n, snap.Lists())
	}
	snap.Invalidate("local")
	if n := list(); n != 2 || snap.Lists() != 2 {
		t.Errorf("after invalidation = %d containers after %d fetches, want 2 after 2", n, snap.Lists())
	}
	rt.seed("web-c", true)
	now = now.Add(2 * time.Minute)
	if n := list(); n != 3 || snap.Lists() != 3 {
		t.Errorf("after max age = %d containers after %d fetches, want 3 after 3", n, snap.Lists())
	}
}

func TestPassSnapshot_NodesDoNotShareListings(t *testing.T) {
	a, b := newFakeRuntime(0), newFakeRuntime(0)
	a.seed("web-1", true)
	snap := NewPassSnapshot(time.Minute)
	ctx := context.Background()

	if got, _ := snap.ListByPrefix(ctx, "a", a, "web-"); len(got) != 1 {
		t.Errorf("node a lists %d, want 1", len(got))
	}
	if got, _ := snap.ListByPrefix(ctx, "b", b, "web-"); len(got) != 0 {
		t.Errorf("node b lists %d, want 0: a listing must never leak across nodes", len(got))
	}
}

func TestSnapshotMaxAgeFromEnv(t *testing.T) {
	env := func(v string) func(string) string { return func(string) string { return v } }
	if got := SnapshotMaxAgeFromEnv(env("3s")); got != 3*time.Second {
		t.Errorf("3s -> %v", got)
	}
	for _, bad := range []string{"", "nope", "-1s", "0"} {
		if got := SnapshotMaxAgeFromEnv(env(bad)); got != defaultSnapshotMaxAge {
			t.Errorf("%q -> %v, want default", bad, got)
		}
	}
}

func TestPassSnapshot_PrefetchedInspectsSkipTheRuntimeForSteadyApps(t *testing.T) {
	rt := &batchRuntime{fakeRuntime: newFakeRuntime(0)}
	snap := NewPassSnapshot(time.Minute)
	var names []string
	const apps = 15
	for i := 0; i < apps; i++ {
		name := fmt.Sprintf("app%02d", i)
		target := ContainerName(name, "img:v1", "")
		rt.seed(target, true)
		names = append(names, target)
	}
	snap.Prefetch(context.Background(), "local", rt, names)

	for i := 0; i < apps; i++ {
		name := fmt.Sprintf("app%02d", i)
		c := New(name, &fakeStore{svc: runningDesired(name)}, rt, WithPassSnapshot(snap, "local"))
		result, err := c.Reconcile(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if cond := conditionOf(t, result); cond.Reason != "AlreadyRunning" {
			t.Fatalf("%s: reason = %q, want AlreadyRunning", name, cond.Reason)
		}
	}
	if rt.batches != 1 {
		t.Errorf("batch reads = %d, want 1", rt.batches)
	}
	if rt.inspectCalls != 0 {
		t.Errorf("per-app InspectByName calls = %d, want 0 for %d steady apps", rt.inspectCalls, apps)
	}
}

func TestPassSnapshot_PrefetchedCrashedContainerIsStillRestarted(t *testing.T) {
	rt := &batchRuntime{fakeRuntime: newFakeRuntime(0)}
	target := ContainerName("web", "img:v1", "")
	rt.seed(target, false)
	snap := NewPassSnapshot(time.Minute)
	snap.Prefetch(context.Background(), "local", rt, []string{target})

	c := New("web", &fakeStore{svc: runningDesired("web")}, rt, WithPassSnapshot(snap, "local"))
	result, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if cond := conditionOf(t, result); cond.Reason != "Deployed" {
		t.Errorf("reason = %q, want Deployed after the restart", cond.Reason)
	}
	if cs, _ := rt.InspectByName(context.Background(), target); cs == nil || !cs.Running {
		t.Errorf("crashed container was not restarted: %+v", cs)
	}
	if rt.createCalls != 0 {
		t.Errorf("createCalls = %d, want 0: a crashed container is restarted, not recreated", rt.createCalls)
	}
}

func TestPassSnapshot_PrefetchedAbsentContainerIsCreated(t *testing.T) {
	rt := &batchRuntime{fakeRuntime: newFakeRuntime(0)}
	target := ContainerName("web", "img:v1", "")
	snap := NewPassSnapshot(time.Minute)
	snap.Prefetch(context.Background(), "local", rt, []string{target})

	c := New("web", &fakeStore{svc: runningDesired("web")}, rt, WithPassSnapshot(snap, "local"))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.createCalls != 1 {
		t.Errorf("createCalls = %d, want 1", rt.createCalls)
	}
}

func TestPassSnapshot_MutationAndAgeSendInspectsBackToTheRuntime(t *testing.T) {
	rt := &batchRuntime{fakeRuntime: newFakeRuntime(0)}
	rt.seed("web-a", true)
	snap := NewPassSnapshot(time.Minute)
	now := time.Now()
	snap.now = func() time.Time { return now }
	ctx := context.Background()
	snap.Prefetch(ctx, "local", rt, []string{"web-a"})

	if cs, _ := snap.Inspect(ctx, "local", rt, "web-a"); cs == nil || rt.inspectCalls != 0 {
		t.Fatalf("fresh batch should answer: state=%v runtime calls=%d", cs, rt.inspectCalls)
	}
	if _, _ = snap.Inspect(ctx, "local", rt, "other"); rt.inspectCalls != 1 {
		t.Errorf("a name outside the batch must reach the runtime, calls=%d", rt.inspectCalls)
	}
	snap.Invalidate("local")
	if _, _ = snap.Inspect(ctx, "local", rt, "web-a"); rt.inspectCalls != 2 {
		t.Errorf("after a mutation the runtime must answer, calls=%d", rt.inspectCalls)
	}

	snap.Prefetch(ctx, "local", rt, []string{"web-a"})
	now = now.Add(2 * time.Minute)
	if _, _ = snap.Inspect(ctx, "local", rt, "web-a"); rt.inspectCalls != 3 {
		t.Errorf("past max age the runtime must answer, calls=%d", rt.inspectCalls)
	}
}

func TestPassSnapshot_PrefetchWithoutBatchSupportChangesNothing(t *testing.T) {
	rt := newFakeRuntime(0)
	rt.seed("web-a", true)
	snap := NewPassSnapshot(time.Minute)
	snap.Prefetch(context.Background(), "local", rt, []string{"web-a"})
	if cs, _ := snap.Inspect(context.Background(), "local", rt, "web-a"); cs == nil || rt.inspectCalls != 1 {
		t.Errorf("state=%v runtime calls=%d, want the runtime to answer", cs, rt.inspectCalls)
	}
}

func TestStopGraceFromEnv(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want time.Duration
	}{
		{"unset", "", 10 * time.Second},
		{"valid", "45s", 45 * time.Second},
		{"minutes", "2m", 2 * time.Minute},
		{"zero", "0s", 10 * time.Second},
		{"negative", "-5s", 10 * time.Second},
		{"garbage", "soon", 10 * time.Second},
		{"bare number", "30", 10 * time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StopGraceFromEnv(func(string) string { return tt.raw })
			if got != tt.want {
				t.Errorf("StopGraceFromEnv(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

// graceRuntime records the timeout passed to Stop.
type graceRuntime struct {
	*fakeRuntime
	got time.Duration
}

func (r *graceRuntime) Stop(ctx context.Context, id string, timeout time.Duration) error {
	r.got = timeout
	return r.fakeRuntime.Stop(ctx, id, timeout)
}

func TestStopContainer_UsesConfiguredGrace(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts []Option
		want time.Duration
	}{
		{"configured", []Option{WithStopGrace(90 * time.Second)}, 90 * time.Second},
		{"default", nil, 10 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt := &graceRuntime{fakeRuntime: newFakeRuntime(0)}
			c := New("app", &fakeStore{svc: runningDesired("app")}, rt, tt.opts...)
			if err := c.stopContainer(context.Background(), "id1"); err != nil {
				t.Fatalf("stopContainer() error = %v", err)
			}
			if rt.got != tt.want {
				t.Errorf("Stop timeout = %v, want %v", rt.got, tt.want)
			}
		})
	}
}

// hungListRuntime blocks every listing until release closes.
type hungListRuntime struct {
	*fakeRuntime
	release chan struct{}
	lists   atomic.Int32
}

func (r *hungListRuntime) ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	r.lists.Add(1)
	<-r.release
	return r.fakeRuntime.ListByPrefix(ctx, prefix)
}

func TestPassSnapshot_HungNodeListingSparesOtherNodesAndIsShared(t *testing.T) {
	hung := &hungListRuntime{fakeRuntime: newFakeRuntime(0), release: make(chan struct{})}
	fast := newFakeRuntime(0)
	fast.seed("web-1", true)
	snap := NewPassSnapshot(time.Minute)
	ctx := context.Background()

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = snap.ListByPrefix(ctx, "hung", hung, "web-")
		}()
	}
	done := make(chan struct{})
	go func() {
		if got, _ := snap.ListByPrefix(ctx, "fast", fast, "web-"); len(got) != 1 {
			t.Errorf("fast node lists %d, want 1", len(got))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a hung node's listing blocked another node")
	}
	close(hung.release)
	wg.Wait()
	if n := hung.lists.Load(); n != 1 {
		t.Fatalf("hung node listed %d times, want one shared fetch", n)
	}
}

// A listing that started before a container change must not be cached as fresh.
func TestPassSnapshot_ListingRacingInvalidateIsNotCached(t *testing.T) {
	rt := &hungListRuntime{fakeRuntime: newFakeRuntime(0), release: make(chan struct{})}
	snap := NewPassSnapshot(time.Minute)
	ctx := context.Background()
	got := make(chan struct{})
	go func() { _, _ = snap.ListByPrefix(ctx, "n", rt, "web-"); close(got) }()
	for rt.lists.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	snap.Invalidate("n")
	rt.seed("web-1", true)
	close(rt.release)
	<-got
	if out, _ := snap.ListByPrefix(ctx, "n", rt, "web-"); len(out) != 1 {
		t.Fatalf("listing after invalidate = %d, want 1 from a fresh fetch", len(out))
	}
}

// A run from an earlier pass that changes a node must invalidate the next pass's snapshot too.
func TestPassSnapshot_ChangeThroughAnotherPassInvalidates(t *testing.T) {
	rt := &batchRuntime{fakeRuntime: newFakeRuntime(0)}
	rt.seed("web-a", true)
	shared := NewSnapshotNodes()
	older := NewPassSnapshot(time.Minute).ShareNodes(shared)
	newer := NewPassSnapshot(time.Minute).ShareNodes(shared)
	ctx := context.Background()
	if got, _ := newer.ListByPrefix(ctx, "n", rt, "web-"); len(got) != 1 {
		t.Fatalf("first listing = %d, want 1", len(got))
	}
	newer.Prefetch(ctx, "n", rt, []string{"web-a"})

	older.Invalidate("n")
	rt.seed("web-b", true)

	if got, _ := newer.ListByPrefix(ctx, "n", rt, "web-"); len(got) != 2 {
		t.Fatalf("listing after another pass changed the node = %d, want 2 from a fresh fetch", len(got))
	}
	if _, _ = newer.Inspect(ctx, "n", rt, "web-a"); rt.inspectCalls != 1 {
		t.Fatalf("inspect after another pass changed the node reached the runtime %d times, want 1", rt.inspectCalls)
	}
}

// ctxListRuntime blocks listings until release closes or the caller gives up.
type ctxListRuntime struct {
	*fakeRuntime
	release chan struct{}
	lists   atomic.Int32
}

func (r *ctxListRuntime) ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	r.lists.Add(1)
	select {
	case <-r.release:
		return r.fakeRuntime.ListByPrefix(ctx, prefix)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// A follower must not inherit the leader's expired deadline as its own failure.
func TestPassSnapshot_FollowerRetriesAfterLeaderContextError(t *testing.T) {
	rt := &ctxListRuntime{fakeRuntime: newFakeRuntime(0), release: make(chan struct{})}
	rt.seed("web-1", true)
	snap := NewPassSnapshot(time.Minute)
	leaderCtx, cancel := context.WithCancel(context.Background())
	leaderDone := make(chan struct{})
	go func() { _, _ = snap.ListByPrefix(leaderCtx, "n", rt, "web-"); close(leaderDone) }()
	for rt.lists.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	type result struct {
		n   int
		err error
	}
	follower := make(chan result, 1)
	go func() {
		got, err := snap.ListByPrefix(context.Background(), "n", rt, "web-")
		follower <- result{len(got), err}
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-leaderDone
	for rt.lists.Load() < 2 {
		time.Sleep(time.Millisecond)
	}
	close(rt.release)
	if r := <-follower; r.err != nil || r.n != 1 {
		t.Fatalf("follower = %d, %v, want 1 container from its own retry", r.n, r.err)
	}
}
