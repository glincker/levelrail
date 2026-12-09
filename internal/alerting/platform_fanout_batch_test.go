package alerting

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

type batchFake struct{ samples []telemetry.Sample }

func (f batchFake) QueryMetrics(_ context.Context, id, metric string, _, _ time.Time) ([]telemetry.Sample, error) {
	var out []telemetry.Sample
	for _, s := range f.samples {
		if s.ResourceID == id && s.Metric == metric {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f batchFake) QueryMetricsMany(_ context.Context, ids, metrics []string, _, _ time.Time) ([]telemetry.Sample, error) {
	var out []telemetry.Sample
	for _, id := range ids {
		for _, m := range metrics {
			s, _ := f.QueryMetrics(context.Background(), id, m, time.Time{}, time.Time{})
			out = append(out, s...)
		}
	}
	return out, nil
}

// perAppOnly hides the batch method so the per-app path runs.
type perAppOnly struct{ f batchFake }

func (p perAppOnly) QueryMetrics(ctx context.Context, id, m string, from, to time.Time) ([]telemetry.Sample, error) {
	return p.f.QueryMetrics(ctx, id, m, from, to)
}

func TestEvaluateErrorRateAllBatchMatchesPerApp(t *testing.T) {
	now := time.Now().UTC()
	var samples []telemetry.Sample
	apps := make([]string, 8)
	for i := range apps {
		apps[i] = fmt.Sprintf("a%d", i)
		id := "service:" + apps[i]
		ts := now.Add(-30 * time.Second)
		samples = append(samples,
			telemetry.Sample{ResourceID: id, Metric: telemetry.MetricHTTPRequests, Timestamp: ts, Value: float64(20 * (i + 1))},
			telemetry.Sample{ResourceID: id, Metric: telemetry.MetricHTTPResponses5xx, Timestamp: ts, Value: float64(i * 3)},
		)
	}
	f := batchFake{samples: samples}
	rule := Rule{ID: DefaultErrorRateRuleID, ResourceID: DefaultRuleResource, Threshold: 1}
	th := DefaultThresholds{ErrorRatePercent: 5, MinRequests: 30}
	a, na, errA := EvaluateErrorRateAll(context.Background(), f, apps, rule, th, now)
	b, nb, errB := EvaluateErrorRateAll(context.Background(), perAppOnly{f}, apps, rule, th, now)
	if errA != nil || errB != nil {
		t.Fatalf("errors: %v %v", errA, errB)
	}
	if na != nb || *a.LastValue != *b.LastValue || a.Firing != b.Firing {
		t.Fatalf("batch (%q %v %v) != per-app (%q %v %v)", na, *a.LastValue, a.Firing, nb, *b.LastValue, b.Firing)
	}
	if na == "" {
		t.Fatal("fixture should fire")
	}
}
