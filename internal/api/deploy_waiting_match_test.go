package api

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/store"
)

func TestBuildWaitingNeverMatchesByName(t *testing.T) {
	t.Parallel()
	rt, _, _ := newTimelineRouter(t)
	rt.buildLoad = heldLoad{[]build.ActiveBuild{{App: "web", Tag: "other/web:zzz", Phase: build.ActiveHeld, WaitReason: "waiting"}}}
	a := store.DeployAttempt{ID: "att_run", ServiceName: "web", Image: "web:abc", Status: store.DeployAttemptStatusRunning}
	if b, ok := rt.buildWaiting(a); ok {
		t.Fatalf("another app's build matched by name: %+v", b)
	}
}

func TestSupersedeWaitingNeedsOptIn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt, db, _ := newTimelineRouter(t)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "att_keep", ServiceName: "web", Image: "web:abc", Branch: "main", Source: store.DeployAttemptSourceWebhook,
		Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	rt.buildLoad = heldLoad{[]build.ActiveBuild{{Tag: "web:abc", Phase: build.ActiveHeld, WaitReason: "waiting"}}}
	rt.supersedeWaiting(ctx, "web", "att_new", "main")
	if got, _ := db.GetDeployAttempt(ctx, "att_keep"); got.Status != store.DeployAttemptStatusRunning {
		t.Fatalf("superseded without cancel_superseded: %q", got.Status)
	}
}

type pullGate struct{ release chan struct{} }

func (g pullGate) Admit(ctx context.Context, wait func(string)) error {
	wait("waiting: host under memory pressure")
	select {
	case <-g.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (pullGate) BuildCap(n int) int { return n }

func TestStaticBuildAndImagePullCountAsWaiting(t *testing.T) {
	rt, _, _ := newTimelineRouter(t)
	a := store.DeployAttempt{ID: "att_static", ServiceName: "site", Image: "site:abc", Status: store.DeployAttemptStatusRunning}
	rt.buildLoad = heldLoad{[]build.ActiveBuild{{AttemptID: a.ID, Tag: "levelrail-static-build:site-abc", Phase: build.ActiveWaiting, WaitReason: "waiting"}}}
	if _, ok := rt.buildWaiting(a); !ok {
		t.Fatal("static build slot wait not reported as waiting")
	}
	rt.buildLoad = nil
	gate := pullGate{release: make(chan struct{})}
	build.SetHostGate(gate)
	t.Cleanup(func() { build.SetHostGate(nil) })
	noted, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- build.AdmitImagePull(build.WithAttempt(context.Background(), a.ID), func(string) { close(noted) })
	}()
	<-noted
	if _, ok := rt.buildWaiting(a); !ok {
		t.Fatal("image pull wait not reported as waiting")
	}
	close(gate.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, ok := rt.buildWaiting(a); ok {
		t.Fatal("still waiting after the pull was admitted")
	}
}

func TestComposeLockWaitIsReportedCancelableAndBounded(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rt, _, _ := newTimelineRouter(t)
	var mu sync.Mutex
	mu.Lock()
	if err := rt.lockComposeDeploy(ctx, "att_lock", &mu, 20*time.Millisecond); err == nil {
		t.Fatal("lock wait not bounded")
	}
	rt.cancels.Register("att_lock")
	bound := rt.cancels.Bind(ctx, "att_lock")
	done := make(chan error, 1)
	go func() { done <- rt.lockComposeDeploy(bound, "att_lock", &mu, time.Hour) }()
	deadline := time.Now().Add(5 * time.Second)
	for _, ok := rt.reaper.waitReason("att_lock"); !ok; _, ok = rt.reaper.waitReason("att_lock") {
		if time.Now().After(deadline) {
			t.Fatal("lock wait not reported")
		}
		time.Sleep(time.Millisecond)
	}
	if !rt.cancels.Stop("att_lock", "someone") {
		t.Fatal("lock wait not cancelable")
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	mu.Unlock()
	if err := rt.lockComposeDeploy(ctx, "att_lock", &mu, time.Second); err != nil {
		t.Fatalf("an abandoned waiter kept the lock: %v", err)
	}
	release := rt.reaper.setBound("att_lock", 2*time.Hour)
	if got := rt.ownedOverdueAfter(ctx, "att_lock", "web"); got <= 2*time.Hour {
		t.Fatalf("compose bound = %s", got)
	}
	release()
}
