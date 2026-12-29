package telemetry

import (
	"context"
	"testing"
	"time"
)

func TestPruneMetricsKeepsOtherSeries(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	old := time.Now().Add(-48 * time.Hour)
	if err := db.WriteSamples(ctx, []Sample{
		{ResourceID: "volume:a", Metric: "volume_used_bytes", Timestamp: old, Value: 1},
		{ResourceID: "volume:a", Metric: "cpu_percent", Timestamp: old, Value: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.PruneMetrics(ctx, time.Now().Add(-time.Hour), "volume_used_bytes"); err != nil {
		t.Fatal(err)
	}
	for metric, want := range map[string]int{"volume_used_bytes": 0, "cpu_percent": 1} {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM metric_samples WHERE metric = ?`, metric).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s samples = %d, want %d", metric, n, want)
		}
	}
}
