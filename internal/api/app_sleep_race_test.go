package api

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// engineStub reports every pass begun after since as Ready and applies one
// ingress pass per nudge, as the real engine and ingress controller do.
type engineStub struct{ nudges atomic.Int32 }

func (e *engineStub) Nudge() {
	e.nudges.Add(1)
	ingress.EndPass(ingress.BeginPass())
}

func (e *engineStub) ReadyPassAfter(string, time.Time) (time.Time, bool) {
	return time.Now(), true
}

func asleepHeldApp(t *testing.T, db *store.DB, name string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []func() error{
		func() error { return db.SetAppSleepIdle(ctx, name, 30, time.Now()) },
		func() error { return db.SetAppSleepHold(ctx, name, true, time.Now()) },
		func() error { return db.UpdateServiceSuspended(ctx, name, true) },
		func() error { return db.SetAppSleeping(ctx, name, true, time.Now()) },
	} {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	// The Ready from before the sleep is what an unchanged verdict leaves stored.
	ready := []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue}}
	if err := db.UpsertConditions(ctx, applicationControllerName(name), ready); err != nil {
		t.Fatal(err)
	}
}

func publishHost(t *testing.T, dial string) {
	t.Helper()
	ingress.PublishBackends([]ingress.ProxyRoute{{Hosts: []string{"fn.example.com"}, BackendDial: dial}}, nil, nil)
	t.Cleanup(func() { ingress.PublishBackends(nil, nil, nil) })
}

// A wake racing the fall leaves the app Ready with the same verdict, so no
// fresh Ready is stored; the held request must still be replayed, not 503.
func TestWakeHookServesWhenReadyVerdictIsUnchanged(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	rt.wakeToken = "tok"
	eng := &engineStub{}
	rt.reconcileNudger = eng
	asleepHeldApp(t, db, "fn")
	shortWakeHold(t, 2*time.Second)
	ingress.PublishBackends(nil, nil, nil)

	rec := wakeHook(rt, "fn", "/run")
	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("wake during the fall = %d, want the 307 replay", rec.Code)
	}
	evs, err := db.ListSleepEvents(context.Background(), "fn", time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Kind == store.SleepEventWakeFailed {
			t.Fatalf("a served wake was recorded as failed: %q", e.Detail)
		}
	}
}

// A visited member that runs but does not listen yet must hold the replay
// until its backend answers, and give the waking page if it never does.
func TestWakeHookWaitsForVisitedBackendToAnswer(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	rt.wakeToken = "tok"
	rt.reconcileNudger = &engineStub{}
	asleepHeldApp(t, db, "fn")
	shortWakeHold(t, 2*time.Second)
	publishHost(t, "10.0.0.1:80")

	var probes atomic.Int32
	prev := wakeBackendProbe
	t.Cleanup(func() { wakeBackendProbe = prev })
	wakeBackendProbe = func(_ context.Context, dial, host string) bool {
		if dial != "10.0.0.1:80" || host != "fn.example.com" {
			t.Errorf("probed %s for %s", dial, host)
		}
		return probes.Add(1) > 3
	}
	if rec := wakeHook(rt, "fn", "/run"); rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("listening member = %d, want 307", rec.Code)
	}
	if n := probes.Load(); n < 4 {
		t.Fatalf("replayed after %d probes, before the backend answered", n)
	}

	asleepHeldApp(t, db, "fn")
	shortWakeHold(t, 300*time.Millisecond)
	wakeBackendProbe = func(context.Context, string, string) bool { return false }
	if rec := wakeHook(rt, "fn", "/run"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("never listening member = %d, want the 503 waking page", rec.Code)
	}
}
