package appsleep

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fleetOf struct{ apps *stackApps }

func (f fleetOf) ListDesiredServices(ctx context.Context) ([]store.DesiredService, error) {
	var out []store.DesiredService
	for n := range f.apps.svcs {
		s, err := f.apps.GetDesiredService(ctx, n)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, nil
}
func (fleetOf) ListNodes(context.Context) ([]store.Node, error)                   { return nil, nil }
func (fleetOf) ListCanaryReleases(context.Context) ([]store.CanaryRelease, error) { return nil, nil }
func (fleetOf) ListDesiredDatabases(context.Context) ([]store.DesiredDatabase, error) {
	return nil, nil
}
func (fleetOf) CountAppStreamsByService(context.Context) (map[string]int, error) { return nil, nil }

func TestDependencyStaysAwakeAndWakesWithItsCaller(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour)
	apps, sleep := newStackApps(), stackSleepRows(old)
	s := &Scheduler{Sleep: sleep, Apps: apps, Fleet: fleetOf{apps}, Traffic: fakeTraffic{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }, ObservedFrom: old}
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !apps.suspended["shop-web"] || apps.suspended["shop-api"] || apps.suspended["shop-db"] {
		t.Fatalf("only the caller may sleep first: %v", apps.suspended)
	}
	for i := 0; i < 2; i++ {
		if err := s.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if !apps.suspended["shop-api"] || !apps.suspended["shop-db"] {
		t.Fatalf("dependencies sleep once nothing awake needs them: %v", apps.suspended)
	}
	apps.calls = nil
	if _, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	want := []string{"start shop-db", "start shop-api", "start shop-web"}
	if len(apps.calls) != 3 || apps.calls[0] != want[0] || apps.calls[1] != want[1] || apps.calls[2] != want[2] {
		t.Fatalf("wake order = %v, want %v", apps.calls, want)
	}
}

type cappedDepSleep struct {
	*fakeSleep
	capped string
}

func (c cappedDepSleep) SpendCapped(_ context.Context, n string) (bool, error) {
	return n == c.capped, nil
}

func TestFailedWakeRestoresStartedDependencies(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	apps, rows := newStackApps(), stackSleepRows(now.Add(-time.Hour))
	for n, r := range rows.rows {
		r.Sleeping, apps.suspended[n] = true, true
	}
	// The deepest dependency starts first, then the capped one stops the wake.
	_, err := Wake(context.Background(), cappedDepSleep{rows, "shop-api"}, apps, nil, "shop-web", now)
	if !errors.Is(err, ErrCapped) || !strings.Contains(err.Error(), "shop-api") {
		t.Fatalf("err = %v, want a capped dependency error naming shop-api", err)
	}
	for n, r := range rows.rows {
		if !r.Sleeping || !apps.suspended[n] {
			t.Errorf("%s must stay asleep after a failed wake: sleeping=%v suspended=%v", n, r.Sleeping, apps.suspended[n])
		}
	}
}
