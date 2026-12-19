package telemetry

import (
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
