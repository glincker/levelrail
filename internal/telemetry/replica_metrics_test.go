package telemetry

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

type replicaStats map[string]uint64

func (r replicaStats) Stats(_ context.Context, _, id string) (docker.ContainerStats, error) {
	return docker.ContainerStats{MemoryUsageBytes: r[id]}, nil
}

func TestCollectStoresReplicaSeriesUpToCap(t *testing.T) {
	db := newTestDB(t)
	c := NewCollector(replicaStats{"a": 10, "b": 90, "c": 20, "solo": 5}, db, time.Second, nil)
	c.SetReplicaSeriesCap(func() int { return 2 })
	targets := []Target{
		{ResourceID: "service:web", ContainerID: "a", Replica: 0, Replicas: 3},
		{ResourceID: "service:web", ContainerID: "b", Replica: 1, Replicas: 3},
		{ResourceID: "service:web", ContainerID: "c", Replica: 2, Replicas: 3},
		{ResourceID: "service:solo", ContainerID: "solo", Replicas: 1},
	}
	if err := c.CollectOnce(context.Background(), targets); err != nil {
		t.Fatal(err)
	}
	from, to := time.Now().Add(-time.Minute), time.Now().Add(time.Minute)
	for _, tc := range []struct {
		resource string
		replica  int
		want     []float64
	}{
		{"service:web", 0, []float64{10}},
		{"service:web", 1, []float64{90}},
		{"service:web", 2, nil},
		{"service:solo", 0, nil},
	} {
		got, err := db.Query(context.Background(), tc.resource, ReplicaMetric("memory_usage_bytes", tc.replica), from, to)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(tc.want) || (len(got) == 1 && got[0].Value != tc.want[0]) {
			t.Errorf("%s replica %d = %+v, want %v", tc.resource, tc.replica, got, tc.want)
		}
	}
}
