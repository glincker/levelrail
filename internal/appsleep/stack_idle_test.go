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

// growingTraffic reports a fresh probe-only request sample for each service on
// every tick, like the real health checks do.
type growingTraffic struct{ at *time.Time }

func (g growingTraffic) LatestByMetric(context.Context, string) ([]telemetry.Sample, error) {
	return []telemetry.Sample{
		{ResourceID: "service:shop-web", Timestamp: *g.at},
		{ResourceID: "service:shop-api", Timestamp: *g.at},
	}, nil
}

func TestStackSleepsWithProbeAndTrickleTrafficOnly(t *testing.T) {
	stackOn(t)
	start := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	now := start
	var samples []telemetry.Sample
	apps := newStackApps()
	delete(apps.svcs, "shop-db")
	apps.svcs["shop-web"].DependsOn = []string{"api"}
	apps.svcs["shop-api"].DependsOn = nil
	r := map[string]*store.AppSleep{}
	for _, n := range []string{"shop-web", "shop-api"} {
		r[n] = &store.AppSleep{ServiceName: n, IdleMinutes: 5, Since: start.Add(-time.Hour)}
	}
	sleep := &fakeSleep{rows: r}
	s := &Scheduler{
		Sleep: sleep, Apps: apps, Traffic: growingTraffic{at: &now},
		Metrics:    fakeMetrics{},
		Breakdowns: fakeBreakdowns{routes: []telemetry.RouteRow{{Route: "/healthz", Requests: 1}}},
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now },
		ObservedFrom: start.Add(-time.Hour),
		Cfg:          Config{NetworkFloorBytesPerMin: 4096, WakeCooldown: 5 * time.Minute},
	}
	var bytes float64
	for i := 0; i < 28 && !apps.suspended["shop-web"]; i++ {
		now = start.Add(time.Duration(i) * 30 * time.Second)
		bytes += 300
		for _, id := range []string{"service:shop-web", "service:shop-api"} {
			samples = append(samples,
				telemetry.Sample{ResourceID: id, Metric: telemetry.MetricHTTPRequests, Timestamp: now, Value: 1},
				telemetry.Sample{ResourceID: id, Metric: "network_rx_bytes", Timestamp: now, Value: bytes},
			)
		}
		s.Metrics = fakeMetrics{samples}
		if err := s.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if !apps.suspended["shop-web"] || !apps.suspended["shop-api"] {
		snap, _ := s.Snapshot("shop-web")
		t.Fatalf("stack never slept: suspended=%v decision=%+v", apps.suspended, snap.Decision)
	}
}
