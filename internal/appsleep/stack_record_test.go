package appsleep

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func sleepStack(t *testing.T, apps *stackApps, sleep *fakeSleep, now time.Time) {
	t.Helper()
	s := &Scheduler{Sleep: sleep, Apps: apps, Traffic: fakeTraffic{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }, ObservedFrom: now.Add(-2 * time.Hour)}
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A member stopped by hand before the stack slept stays stopped when it wakes.
func TestStackWakeRestartsOnlyWhatSleepStopped(t *testing.T) {
	stackOn(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	apps, sleep := newStackApps(), stackSleepRows(now.Add(-2*time.Hour))
	delete(sleep.rows, "shop-api")
	apps.suspended["shop-api"] = true
	sleepStack(t, apps, sleep, now)
	if !apps.suspended["shop-web"] || !apps.suspended["shop-db"] {
		t.Fatalf("stack should be asleep: %v", apps.suspended)
	}
	if woke, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now); err != nil || !woke {
		t.Fatalf("woke=%v err=%v", woke, err)
	}
	if !apps.suspended["shop-api"] || apps.suspended["shop-web"] || apps.suspended["shop-db"] {
		t.Fatalf("suspended = %v, want only the hand-stopped member still down", apps.suspended)
	}
}

type cappedMember struct {
	*fakeSleep
	capped string
}

func (c cappedMember) SpendCapped(_ context.Context, n string) (bool, error) {
	return n == c.capped, nil
}

// A member held by a spend cap stays stopped and does not hold back the rest.
func TestStackWakeChecksEachMember(t *testing.T) {
	stackOn(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	apps, sleep := newStackApps(), stackSleepRows(now.Add(-2*time.Hour))
	sleepStack(t, apps, sleep, now)
	apps.calls = nil
	woke, err := Wake(context.Background(), cappedMember{sleep, "shop-db"}, apps, nil, "shop-web", now)
	if err != nil || !woke || apps.suspended["shop-web"] || apps.suspended["shop-api"] || !apps.suspended["shop-db"] || !sleep.rows["shop-db"].Sleeping {
		t.Fatalf("woke=%v err=%v suspended=%v, want only the capped member left asleep", woke, err, apps.suspended)
	}
}

// A stack that slept as one wakes as one even after stack sleep was turned off.
func TestStackWakeFollowsTheRecordNotTheSetting(t *testing.T) {
	stackOn(t)
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	apps, sleep := newStackApps(), stackSleepRows(now.Add(-2*time.Hour))
	delete(sleep.rows, "shop-api")
	delete(sleep.rows, "shop-db")
	sleepStack(t, apps, sleep, now)
	SetStackSource(nil)
	if got := WakeTarget(context.Background(), sleep, apps, "shop-api"); got != "shop-web" {
		t.Fatalf("wake target = %q, want the member whose sleep stopped it", got)
	}
	if woke, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now); err != nil || !woke {
		t.Fatalf("woke=%v err=%v", woke, err)
	}
	for n, down := range apps.suspended {
		if down {
			t.Errorf("%s left stopped", n)
		}
	}
	if got := HoldSettings(context.Background(), sleep, apps, "shop-api"); got.ServiceName != "shop-web" || !got.Since.Equal(now) {
		t.Fatalf("hold settings = %+v, want shop-web's row woken at %v", got, now)
	}
}
