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

func (g *fakeSleepGate) StackSleep(context.Context) bool { return true }

func (g *fakeSleepGate) Waking(string) (uint64, bool) { return 0, false }

func (g *fakeSleepGate) Woken(string, uint64) {}

func TestController_Sleep_StackMemberWithoutSettingGetsWakeRoute(t *testing.T) {
	web := store.DesiredService{Name: "shop-web", AppID: "shop", Image: "img:v1", Port: 80, Replicas: 1, Suspended: true, Domains: []string{"web.example.com"}}
	db := store.DesiredService{Name: "shop-db", AppID: "shop", Image: "img:v1", Replicas: 1, Suspended: true}
	applier := &fakeApplier{}
	src := fakeSleepSource{rows: []store.AppSleep{{ServiceName: "shop-db", IdleMinutes: 30, Sleeping: true}}}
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
	if got := dial(); got == "127.0.0.1:8080" {
		t.Fatalf("ready dial = %q, want the backend", got)
	}
	if _, ok := gate.Waking(svc.Name); ok {
		t.Fatal("mark kept after the backend was published")
	}
}
