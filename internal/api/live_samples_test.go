package api

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

func TestLatestByMetricDropsSilentResources(t *testing.T) {
	tdb, err := telemetry.Open(context.Background(), filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatalf("open telemetry: %v", err)
	}
	t.Cleanup(func() { _ = tdb.Close() })
	now := time.Now().UTC()
	if err := tdb.WriteSamples(context.Background(), []telemetry.Sample{
		{ResourceID: "service:running", Metric: "cpu_percent", Timestamp: now, Value: 1},
		{ResourceID: "service:stopped", Metric: "cpu_percent", Timestamp: now.Add(-time.Hour), Value: 90},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	rt := NewRouter(discardLogger(), testBrand(), openTestDB(t))
	rt.telemetry = telemetry.NewLocalFederator(tdb)

	got, err := rt.latestByMetric(context.Background(), "cpu_percent")
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if len(got) != 1 || got[0].ResourceID != "service:running" {
		t.Fatalf("got %+v, want only the running app", got)
	}
}
