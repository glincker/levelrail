package telemetry

import (
	"context"
	"testing"
	"time"
)

func TestQueryWorstReplica(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	const metric = "memory_usage_bytes"
	at := func(id, m string, ago time.Duration, v float64) Sample {
		return Sample{ResourceID: id, Metric: m, Timestamp: now.Add(-ago), Value: v}
	}
	if err := db.WriteSamples(ctx, []Sample{
		at("service:web", metric, 20*time.Second, 200),
		at("service:web", ReplicaMetric(metric, 0), 20*time.Second, 100),
		at("service:web", ReplicaMetric(metric, 1), 20*time.Second, 300),
		at("service:web", metric, 10*time.Second, 150),
		at("service:web", ReplicaMetric(metric, 0), 10*time.Second, 250),
		at("service:web", ReplicaMetric(metric, 1), 10*time.Second, 50),
		at("service:one", metric, 10*time.Second, 70),
	}); err != nil {
		t.Fatal(err)
	}
	src := NewLocalFederator(db)

	got, err := QueryWorstReplica(ctx, src, "service:web", metric, 10, now.Add(-time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Samples) != 2 || got.Samples[0].Value != 300 || got.Samples[1].Value != 250 {
		t.Fatalf("samples = %+v, want 300 then 250", got.Samples)
	}
	if got.Latest == nil || *got.Latest != 0 || got.Peak == nil || *got.Peak != 1 {
		t.Fatalf("latest, peak = %v, %v, want 0, 1", got.Latest, got.Peak)
	}

	one, err := QueryWorstReplica(ctx, src, "service:one", metric, 10, now.Add(-time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Samples) != 1 || one.Samples[0].Value != 70 || one.Latest != nil || one.Peak != nil {
		t.Fatalf("single replica = %+v, want the plain series", one)
	}
}
