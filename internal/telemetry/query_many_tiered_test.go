package telemetry

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestQueryMany_TieredMatchesPerSeries(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	db.SetClock(func() time.Time { return now })
	ids, metrics := []string{"service:a", "service:b"}, []string{"cpu_percent", MetricHTTPRequests}
	var seed []Sample
	for i, id := range ids {
		for j, m := range metrics {
			for _, age := range []time.Duration{20 * time.Hour, 3 * time.Hour, 3*time.Hour - time.Second, time.Minute} {
				seed = append(seed, Sample{ResourceID: id, Metric: m, Timestamp: now.Add(-age), Value: float64(i*10 + j + 1)})
			}
		}
	}
	if err := db.WriteSamples(ctx, seed); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Rollup(ctx, now); err != nil {
		t.Fatal(err)
	}
	for _, span := range []time.Duration{24 * time.Hour, 30 * 24 * time.Hour} {
		var want []Sample
		for _, id := range ids {
			for _, m := range metrics {
				ss, err := db.Query(ctx, id, m, now.Add(-span), now)
				if err != nil {
					t.Fatal(err)
				}
				for i := range ss {
					ss[i].ResourceID, ss[i].Metric = id, m
				}
				want = append(want, ss...)
			}
		}
		got, err := db.QueryMany(ctx, ids, metrics, now.Add(-span), now)
		if err != nil {
			t.Fatal(err)
		}
		if len(want) == 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("span %s: got %+v, want %+v", span, got, want)
		}
	}
}
