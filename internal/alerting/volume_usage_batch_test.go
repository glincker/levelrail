package alerting

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

type batchVolumeMetrics struct {
	fakeVolumeMetrics
	samples []telemetry.Sample
	calls   int
}

func (b *batchVolumeMetrics) QueryMetricsMany(context.Context, []string, []string, time.Time, time.Time) ([]telemetry.Sample, error) {
	b.calls++
	return b.samples, nil
}

func TestPrefetchVolumeMetrics_OneReadForAllVolumes(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	vols := []VolumeRef{{ID: "a/data"}, {ID: "b/data"}}
	src := &batchVolumeMetrics{}
	for _, v := range vols {
		id := VolumeResourceID(v.ID)
		src.samples = append(src.samples,
			telemetry.Sample{ResourceID: id, Metric: MetricVolumeUsedBytes, Timestamp: now.Add(-time.Minute), Value: 50},
			telemetry.Sample{ResourceID: id, Metric: MetricVolumeTotalBytes, Timestamp: now.Add(-time.Minute), Value: 100},
		)
	}
	got, err := PrefetchVolumeMetrics(ctx, src, vols, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vols {
		s, err := ReadVolumeStatus(ctx, got, v, VolumePolicy{SampleInterval: time.Minute}, now)
		if err != nil {
			t.Fatal(err)
		}
		if want := []any{VolumeStatusOK, 50.0}; !reflect.DeepEqual([]any{s.Status, s.Percent}, want) {
			t.Errorf("%s: status %v percent %v", v.ID, s.Status, s.Percent)
		}
	}
	if src.calls != 1 {
		t.Errorf("batch calls = %d, want 1", src.calls)
	}
}
