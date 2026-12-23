package telemetry

import (
	"context"
	"testing"
	"time"
)

func TestWakingWindowEmitsOwnMetricNotErrors(t *testing.T) {
	w := RequestWindow{Waking: 3}
	got := map[string]float64{}
	for _, s := range w.Samples("service:web", time.Unix(1_700_000_000, 0)) {
		got[s.Metric] = s.Value
	}
	if got[MetricHTTPWaking] != 3 {
		t.Fatalf("waking = %v, want 3", got[MetricHTTPWaking])
	}
	if _, ok := got[MetricHTTPResponses5xx]; ok {
		t.Error("waking must not write the 5xx metric")
	}
	if !IsSumMetric(MetricHTTPWaking) {
		t.Error("waking must roll up as a sum")
	}
}

func TestSummarizeRequestsReturnsWaking(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Unix(1_700_000_100, 0).UTC()
	w := RequestWindow{Requests: 10, Status2xx: 10, Waking: 4}
	if err := db.RecordRequests(ctx, map[string]RequestWindow{"web": w}, now.Add(-30*time.Second)); err != nil {
		t.Fatal(err)
	}
	sum, err := SummarizeRequests(ctx, NewLocalFederator(db), "web", time.Minute, now)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Waking != 4 || sum.ErrorRate5xx != 0 {
		t.Errorf("summary = %+v", sum)
	}
}
