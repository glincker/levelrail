package telemetry

import (
	"testing"
	"time"
)

func TestAggregate_RequestCountersTotalPerBucket(t *testing.T) {
	from := time.Unix(1_700_000_000, 0).UTC()
	at := from.Add(5 * time.Second)
	tests := []struct {
		metric string
		want   float64
	}{
		{MetricHTTPRequests, 140},
		{"cpu_percent", 28},
	}
	for _, tc := range tests {
		t.Run(tc.metric, func(t *testing.T) {
			got := Aggregate([]Sample{
				{Metric: tc.metric, Timestamp: at, Value: 40, Count: 4, Sum: 40, Min: 5, Max: 15},
				{Metric: tc.metric, Timestamp: at.Add(time.Second), Value: 100},
			}, from, time.Minute)
			if len(got) != 1 || got[0].Value != tc.want {
				t.Fatalf("got %+v, want value %v", got, tc.want)
			}
		})
	}
}
