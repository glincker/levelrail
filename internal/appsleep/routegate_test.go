package appsleep

import (
	"context"
	"testing"
	"time"
)

type passNudger struct{ pass func() }

func (n passNudger) Nudge() { go n.pass() }

func gateFor(t *testing.T) *RouteGate {
	old := Routes
	t.Cleanup(func() { Routes = old })
	Routes = &RouteGate{}
	_, live := Routes.BeginPass()
	live()
	return Routes
}

func TestSleepStopsOnlyAfterTheWakeRouteIsLive(t *testing.T) {
	stackOn(t)
	g := gateFor(t)
	apps, sleep := newStackApps(), stackSleepRows(time.Now())
	var published bool
	nudger := passNudger{pass: func() {
		falling, live := g.BeginPass()
		if len(falling) == 0 {
			return
		}
		if len(falling) != 3 || len(apps.calls) != 0 {
			t.Errorf("falling = %v, stops before the route = %v", falling, apps.calls)
		}
		published = true
		live()
	}}
	if err := Sleep(context.Background(), sleep, apps, nudger, "shop-web", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !published || len(apps.calls) != 3 || g.Falling("shop-web") {
		t.Fatalf("published=%v stops=%v falling=%v", published, apps.calls, g.Falling("shop-web"))
	}
}

func TestSleepStillStopsWhenTheRouteNeverApplies(t *testing.T) {
	t.Setenv(EnvRouteWait, "20ms")
	gateFor(t)
	sleep := stackSleepRows(time.Now())
	apps := newStackApps()
	if err := Sleep(context.Background(), sleep, apps, passNudger{pass: func() {}}, "shop-web", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !apps.suspended["shop-web"] || !sleep.rows["shop-web"].Sleeping {
		t.Fatal("a failed ingress apply must not keep the app awake")
	}
}

func TestWakeTargetWakesTheStackForAMemberWithoutSetting(t *testing.T) {
	stackOn(t)
	apps, sleep := newStackApps(), stackSleepRows(time.Now())
	delete(sleep.rows, "shop-web")
	if err := Sleep(context.Background(), sleep, apps, nil, "shop-api", time.Now()); err != nil {
		t.Fatal(err)
	}
	target := WakeTarget(context.Background(), sleep, apps, "shop-web")
	if target == "shop-web" {
		t.Fatalf("target = %s, want a sleeping member", target)
	}
	if woke, err := Wake(context.Background(), sleep, apps, nil, target, time.Now()); err != nil || !woke {
		t.Fatalf("woke=%v err=%v", woke, err)
	}
	if apps.suspended["shop-web"] {
		t.Fatal("the visited member is still stopped")
	}
}
