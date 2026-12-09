package ingress

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

type fakeSleepGate struct{ applied int }

func (g *fakeSleepGate) BeginPass() (map[string]bool, func()) {
	return map[string]bool{"web": true}, func() { g.applied++ }
}

func (g *fakeSleepGate) WakeWindow() time.Duration { return time.Minute }

func (g *fakeSleepGate) Waking(string) (uint64, time.Time, bool) { return 0, time.Time{}, false }

func (g *fakeSleepGate) Woken(string, uint64) {}

func TestController_Sleep_StackMemberWithoutSettingGetsWakeRoute(t *testing.T) {
	web := store.DesiredService{Name: "shop-web", AppID: "shop", Image: "img:v1", Port: 80, Replicas: 1, Suspended: true, Domains: []string{"web.example.com"}}
	db := store.DesiredService{Name: "shop-db", AppID: "shop", Image: "img:v1", Replicas: 1, Suspended: true}
	applier := &fakeApplier{}
	src := fakeSleepSource{rows: []store.AppSleep{{ServiceName: "shop-db", IdleMinutes: 30, Sleeping: true, StackMembers: []string{"shop-db", "shop-web"}}}}
	c := New(&fakeStore{services: []store.DesiredService{web, db}}, newFakeRuntime(), applier, WithLogger(slog.New(slog.DiscardHandler)),
		WithAppWake(src, "127.0.0.1:8080", "tok"), WithSleepGate(&fakeSleepGate{}))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	routes := applier.routes(t)
	if len(routes) != 1 || len(routes[0].Handle) < 2 {
		t.Fatalf("routes = %+v, want one wake route", routes)
	}
	rp, ok := routes[0].Handle[len(routes[0].Handle)-1].(ingress.ReverseProxyHandler)
	if !ok || rp.Headers.Request.Set[ingress.WakeAppHeader][0] != "shop-web" {
		t.Fatalf("handler = %+v, want the wake hook for shop-web", routes[0].Handle)
	}
}

func TestController_Sleep_FallingAppGetsWakeRouteWhileStillRunning(t *testing.T) {
	svc := lbService(1)
	rt := newFakeRuntime()
	rt.seedRunning(replicaName(svc, 0), 30000)
	applier := &fakeApplier{}
	gate := &fakeSleepGate{}
	src := fakeSleepSource{rows: []store.AppSleep{{ServiceName: "web", IdleMinutes: 30, Sleeping: true}}}
	c := New(&fakeStore{services: []store.DesiredService{svc}}, rt, applier, WithLogger(slog.New(slog.DiscardHandler)),
		WithAppWake(src, "127.0.0.1:8080", "tok"), WithSleepGate(gate))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	routes := applier.routes(t)
	if len(routes) != 1 || len(routes[0].Handle) < 2 {
		t.Fatalf("routes = %+v, want one wake route", routes)
	}
	if rp, ok := routes[0].Handle[len(routes[0].Handle)-1].(ingress.ReverseProxyHandler); !ok || rp.Upstreams[0].Dial != "127.0.0.1:8080" {
		t.Fatalf("handler = %+v, want the wake hook", routes[0].Handle[len(routes[0].Handle)-1])
	}
	if gate.applied != 1 {
		t.Fatalf("applied = %d, want 1", gate.applied)
	}
}

// A woken app with no backend yet must stay on the wake route, not fall to the hold page.
func TestController_Sleep_WakingAppKeepsWakeRouteUntilBackend(t *testing.T) {
	svc := lbService(1)
	rt := newFakeRuntime()
	applier := &fakeApplier{}
	gate := &appsleep.RouteGate{}
	holds := ingress.NewHoldTracker(time.Minute)
	holds.Routed(svc.Domains[0], time.Now())
	c := New(&fakeStore{services: []store.DesiredService{svc}}, rt, applier, WithLogger(slog.New(slog.DiscardHandler)),
		WithAppWake(fakeSleepSource{}, "127.0.0.1:8080", "tok"), WithSleepGate(gate), WithHoldTracker(holds))
	gate.MarkWaking(time.Minute, svc.Name)
	dial := func() string {
		t.Helper()
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
		h := applier.routes(t)[0].Handle
		rp, ok := h[len(h)-1].(ingress.ReverseProxyHandler)
		if !ok {
			t.Fatalf("handler = %+v, want a proxy", h[len(h)-1])
		}
		return rp.Upstreams[0].Dial
	}
	if got := dial(); got != "127.0.0.1:8080" {
		t.Fatalf("mid wake dial = %q, want the wake hook", got)
	}
	rt.seedRunning(replicaName(svc, 0), 30000)
	setCreated(rt, replicaName(svc, 0), time.Now().Add(time.Second))
	if got := dial(); got == "127.0.0.1:8080" {
		t.Fatalf("ready dial = %q, want the backend", got)
	}
	if _, _, ok := gate.Waking(svc.Name); ok {
		t.Fatal("mark kept after the backend was published")
	}
}

func setCreated(rt *fakeRuntime, name string, at time.Time) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.containers[name].Created = at
}

// The old container, still stopping with its Ready from before sleep, must not end the wake.
func TestController_Sleep_OldContainerMidWakeKeepsTheWakeMark(t *testing.T) {
	svc := lbService(1)
	rt := newFakeRuntime()
	rt.seedRunning(replicaName(svc, 0), 30000)
	setCreated(rt, replicaName(svc, 0), time.Now().Add(-time.Hour))
	applier := &fakeApplier{}
	gate := &appsleep.RouteGate{}
	holds := ingress.NewHoldTracker(time.Minute)
	c := New(&fakeStore{services: []store.DesiredService{svc}, readyAt: map[string]time.Time{svc.Name: time.Now().Add(-time.Hour)}}, rt, applier,
		WithLogger(slog.New(slog.DiscardHandler)), WithAppWake(fakeSleepSource{}, "127.0.0.1:8080", "tok"), WithSleepGate(gate), WithHoldTracker(holds))
	gate.MarkWaking(time.Minute, svc.Name)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := gate.Waking(svc.Name); !ok {
		t.Fatal("the old container cleared the wake mark")
	}
	rt.mu.Lock()
	delete(rt.containers, replicaName(svc, 0))
	rt.mu.Unlock()
	c.remoteDials.forgetLocal(svc.Name)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := applier.routes(t)[0].Handle
	if rp, ok := h[len(h)-1].(ingress.ReverseProxyHandler); !ok || rp.Upstreams[0].Dial != "127.0.0.1:8080" {
		t.Fatalf("handler = %+v, want the wake hook once the old container is gone", h[len(h)-1])
	}
}

// After a restart lost the mark, a row woken moments ago keeps its wake route.
func TestController_Sleep_RecentWakeWithoutMarkKeepsWakeRoute(t *testing.T) {
	svc := lbService(1)
	applier := &fakeApplier{}
	holds := ingress.NewHoldTracker(time.Minute)
	holds.Routed(svc.Domains[0], time.Now())
	src := fakeSleepSource{rows: []store.AppSleep{{ServiceName: svc.Name, IdleMinutes: 30, Since: time.Now().Add(-5 * time.Second)}}}
	c := New(&fakeStore{services: []store.DesiredService{svc}}, newFakeRuntime(), applier, WithLogger(slog.New(slog.DiscardHandler)),
		WithAppWake(src, "127.0.0.1:8080", "tok"), WithSleepGate(&appsleep.RouteGate{}), WithHoldTracker(holds))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	h := applier.routes(t)[0].Handle
	if rp, ok := h[len(h)-1].(ingress.ReverseProxyHandler); !ok || rp.Upstreams[0].Dial != "127.0.0.1:8080" {
		t.Fatalf("handler = %+v, want the wake hook", h[len(h)-1])
	}
}
