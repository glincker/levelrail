package alerting

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

type fakeVolumes []VolumeRef

func (f fakeVolumes) ListVolumes(context.Context) ([]VolumeRef, error) { return f, nil }

type fakeVolumeMetrics struct{ used, total float64 }

func (f *fakeVolumeMetrics) QueryMetrics(_ context.Context, _, metric string, _, to time.Time) ([]telemetry.Sample, error) {
	v := f.used
	if metric == MetricVolumeTotalBytes {
		v = f.total
	}
	return []telemetry.Sample{{Metric: metric, Timestamp: to, Value: v}}, nil
}

func TestEvaluateVolumeUsageFiresOnceAndResolves(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	m := &fakeVolumeMetrics{used: 91, total: 100}
	vols := fakeVolumes{{ID: "v1", Name: "data", App: "web"}}
	r := Rule{ID: "r1", Kind: KindVolumeUsage}
	p := VolumePolicy{ThresholdPercent: 90, SampleInterval: time.Hour}

	r1, notices, err := EvaluateVolumeUsage(ctx, vols, m, nil, r, p, now, nil)
	if err != nil || !r1.Firing || len(notices) != 1 {
		t.Fatalf("first: firing=%v notices=%d err=%v", r1.Firing, len(notices), err)
	}
	first := *r1.FiringSince

	r2, _, _ := EvaluateVolumeUsage(ctx, vols, m, nil, r1, p, now.Add(time.Minute), nil)
	if !r2.Firing || !r2.FiringSince.Equal(first) {
		t.Fatalf("second: stayed firing with same start expected, got firing=%v", r2.Firing)
	}

	m.used = 50
	r3, notices, _ := EvaluateVolumeUsage(ctx, vols, m, nil, r2, p, now.Add(2*time.Minute), nil)
	if r3.Firing || len(notices) != 0 {
		t.Fatalf("third: expected resolved, firing=%v notices=%d", r3.Firing, len(notices))
	}
}

type growingMetrics struct{ end time.Time }

func (g growingMetrics) QueryMetrics(_ context.Context, _, metric string, _, _ time.Time) ([]telemetry.Sample, error) {
	if metric != MetricVolumeUsedBytes {
		return []telemetry.Sample{{Timestamp: g.end, Value: 100 << 30}}, nil
	}
	var out []telemetry.Sample
	// 10 GiB a day, half a day apart, ending at 40 GiB.
	for i := range 7 {
		out = append(out, telemetry.Sample{Timestamp: g.end.Add(time.Duration(i-6) * 12 * time.Hour), Value: float64((i + 2) * 5 << 30)})
	}
	return out, nil
}

func TestEvaluateVolumeUsageForecastGrowthAndStale(t *testing.T) {
	now := time.Now()
	vols := fakeVolumes{{ID: "web/data", Name: "data", App: "web"}}
	p := VolumePolicy{ForecastWarnDays: 14, GrowthBytesPerDay: 5 << 30, SampleInterval: time.Hour, Budgets: map[string]int64{"web/data": 80 << 30}}
	_, notices, err := EvaluateVolumeUsage(context.Background(), vols, growingMetrics{end: now}, nil, Rule{}, p, now, nil)
	if err != nil || len(notices) != 2 || !strings.Contains(notices[0], "full in about 4 days") || !strings.Contains(notices[1], "growing 10.00 GiB") {
		t.Fatalf("growth: %v %v", notices, err)
	}
	_, notices, _ = EvaluateVolumeUsage(context.Background(), vols, growingMetrics{end: now.Add(-6 * time.Hour)}, nil, Rule{}, p, now, nil)
	if len(notices) != 1 || !strings.Contains(notices[0], "no size reading") {
		t.Fatalf("stale: %v", notices)
	}
}

func TestEvaluateVolumeUsageScopedToOneApp(t *testing.T) {
	vols := fakeVolumes{{ID: "web/data", App: "web"}, {ID: "api/data", App: "api"}}
	r := Rule{ID: "r1", Kind: KindVolumeUsage, ResourceID: "service:api"}
	_, notices, err := EvaluateVolumeUsage(context.Background(), vols, &fakeVolumeMetrics{used: 91, total: 100}, nil, r, VolumePolicy{ThresholdPercent: 90, SampleInterval: time.Hour}, time.Now(), nil)
	if err != nil || len(notices) != 1 || !strings.HasPrefix(notices[0], "api/data:") {
		t.Fatalf("notices = %v, %v", notices, err)
	}
}
