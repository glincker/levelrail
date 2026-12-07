package appsleep

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

type eventSleep struct {
	*fakeSleep
	events []store.SleepEvent
}

func (f *eventSleep) AddSleepEvent(_ context.Context, e store.SleepEvent) (int64, error) {
	f.events = append(f.events, e)
	return int64(len(f.events)), nil
}

func (f *eventSleep) AddAppEvent(context.Context, store.AppEvent) error { return nil }

func TestStackRecordsAndMeasuresEveryMember(t *testing.T) {
	stackOn(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour)
	apps, sleep := newStackApps(), &eventSleep{fakeSleep: stackSleepRows(old)}
	delete(sleep.rows, "shop-db")
	var samples []telemetry.Sample
	for _, n := range []string{"shop-web", "shop-api", "shop-db"} {
		samples = append(samples, telemetry.Sample{ResourceID: "service:" + n, Metric: MetricUsageMemory, Timestamp: now.Add(-time.Minute), Value: 512})
	}
	s := &Scheduler{Sleep: sleep, Apps: apps, Events: sleep, Traffic: fakeTraffic{}, Metrics: fakeMetrics{samples}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }, ObservedFrom: old}
	if err := s.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	slept := map[string]bool{}
	for _, e := range sleep.events {
		if e.Kind == store.SleepEventSlept && e.MemoryBytes != nil && *e.MemoryBytes == 512 {
			slept[e.ServiceName] = true
		}
	}
	if len(slept) != 3 {
		t.Fatalf("measured slept events for %v, want all three", slept)
	}
	sleep.events = nil
	if _, err := Wake(context.Background(), sleep, apps, nil, "shop-web", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(sleep.events) != 2 {
		t.Fatalf("companion wake events = %+v, want api and db", sleep.events)
	}
}
