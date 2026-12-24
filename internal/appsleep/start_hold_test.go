package appsleep

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func holdStartsOf(t *testing.T, held string) {
	t.Helper()
	SetStartHoldSource(func(_ context.Context, name string) (string, error) {
		if name == held {
			return "saved changes", nil
		}
		return "", nil
	})
	t.Cleanup(func() { SetStartHoldSource(nil) })
}

func TestWakeRefusesHeldApp(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	apps, sleep := newStackApps(), stackSleepRows(now)
	apps.suspended["shop-web"], sleep.rows["shop-web"].Sleeping = true, true
	holdStartsOf(t, "shop-web")
	woke, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now)
	if woke || !errors.Is(err, ErrStartHeld) || !apps.suspended["shop-web"] || !sleep.rows["shop-web"].Sleeping {
		t.Fatalf("woke = %v, err = %v, stopped = %v", woke, err, apps.suspended["shop-web"])
	}
	// Started by hand already, so only the stale mark is left to clear.
	apps.suspended["shop-web"] = false
	if _, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now); err != nil || sleep.rows["shop-web"].Sleeping {
		t.Fatalf("wake of a running app: %v, sleeping = %v", err, sleep.rows["shop-web"].Sleeping)
	}
}

func TestStackWakeLeavesHeldMemberAsleep(t *testing.T) {
	stackOn(t)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	apps, sleep := newStackApps(), stackSleepRows(now)
	if err := Sleep(context.Background(), sleep, apps, nil, "shop-web", now); err != nil {
		t.Fatal(err)
	}
	holdStartsOf(t, "shop-api")
	if _, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now); err != nil {
		t.Fatal(err)
	}
	if apps.suspended["shop-web"] || apps.suspended["shop-db"] || !apps.suspended["shop-api"] || !sleep.rows["shop-api"].Sleeping {
		t.Fatalf("stopped = %v", apps.suspended)
	}
}

func TestTickKeepsHeldAppAwake(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour)
	apps := newStackApps()
	sleep := &fakeSleep{rows: map[string]*store.AppSleep{"shop-web": {ServiceName: "shop-web", IdleMinutes: 30, Since: old}}}
	s := &Scheduler{Sleep: sleep, Apps: apps, Traffic: fakeTraffic{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }, ObservedFrom: old}
	holdStartsOf(t, "shop-web")
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if snap, _ := s.Snapshot("shop-web"); apps.suspended["shop-web"] || snap.HeldBy == "" {
		t.Fatalf("stopped = %v, held by %q", apps.suspended["shop-web"], snap.HeldBy)
	}
	SetStartHoldSource(nil)
	if err := s.Tick(context.Background()); err != nil || !apps.suspended["shop-web"] {
		t.Fatalf("err = %v, stopped = %v once nothing is held", err, apps.suspended["shop-web"])
	}
}

type listedSleepEvents struct{ recSleepEvents }

func (l *listedSleepEvents) ListSleepEvents(_ context.Context, _ string, since time.Time, _ int) ([]store.SleepEvent, error) {
	var out []store.SleepEvent
	for _, e := range l.events {
		if !e.At.Before(since) {
			out = append(out, e)
		}
	}
	return out, nil
}

func TestRecordHeldOncePerSleep(t *testing.T) {
	slept := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	ev := &listedSleepEvents{}
	record := func(at, since time.Time, err error) {
		RecordHeld(context.Background(), ev, nil, store.SleepEvent{ServiceName: "web", Kind: store.SleepEventWakeFailed, At: at, Detail: err.Error()}, since)
	}
	record(slept.Add(time.Minute), slept, StartHeldError("saved changes"))
	record(slept.Add(2*time.Minute), slept, fmt.Errorf("dependency %q cannot wake: %w", "db", StartHeldError("other")))
	if len(ev.events) != 1 {
		t.Fatalf("%d events for one hold", len(ev.events))
	}
	again := slept.Add(time.Hour)
	record(again.Add(time.Minute), again, StartHeldError("saved changes"))
	if len(ev.events) != 2 {
		t.Fatalf("%d events, want one more for the next sleep", len(ev.events))
	}
}

func TestPortWakeHeldAppBindsAgain(t *testing.T) {
	h := newPW(t, "", nil)
	holdStartsOf(t, "grafana")
	h.m.Sync(context.Background())
	if err := roundTrip(t, h.addr(), "x"); err == nil {
		t.Fatal("a held app answered")
	}
	deadline := time.Now().Add(2 * time.Second)
	for !h.m.Status("grafana").Active && time.Now().Before(deadline) {
		h.m.Sync(context.Background())
		time.Sleep(10 * time.Millisecond)
	}
	if !h.m.Status("grafana").Active || h.apps.starts.Load() != 0 || h.st.grafanaErr() != "" {
		t.Fatalf("active = %v, starts = %d, error = %q", h.m.Status("grafana").Active, h.apps.starts.Load(), h.st.grafanaErr())
	}
}
