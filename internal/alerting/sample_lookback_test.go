package alerting

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

type windowedSamples []telemetry.Sample

func (w windowedSamples) QueryMetrics(_ context.Context, _, _ string, from, to time.Time) ([]telemetry.Sample, error) {
	var out []telemetry.Sample
	for _, s := range w {
		if !s.Timestamp.Before(from) && !s.Timestamp.After(to) {
			out = append(out, s)
		}
	}
	return out, nil
}

func TestSlowSampling(t *testing.T) {
	SetSampleLookbackSource(func() time.Duration { return telemetry.CumulativeLookback(time.Minute, time.Minute) })
	t.Cleanup(func() { sampleLookbackSource.Store(nil) })
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	source := windowedSamples{{Timestamp: start, Value: 95}, {Timestamp: start.Add(4 * time.Minute), Value: 95}}

	rule := baseRule()
	rule.ForDuration = 5 * time.Minute
	for at := time.Duration(0); at <= 12*time.Minute; at += 30 * time.Second {
		next, err := EvaluateThreshold(context.Background(), source, rule, start.Add(at))
		if err != nil {
			t.Fatal(err)
		}
		if wantFiring := at >= 5*time.Minute; next.Firing != wantFiring || (!wantFiring && next.PendingSince == nil) {
			t.Fatalf("at %s: firing=%v pending=%v", at, next.Firing, next.PendingSince)
		}
		rule = next
	}
	gone, err := EvaluateThreshold(context.Background(), source, rule, start.Add(12*time.Minute+30*time.Second))
	if err != nil || gone.Firing {
		t.Fatalf("no sample inside the window must resolve: firing=%v err=%v", gone.Firing, err)
	}
}

func TestSlowSamplingFloor(t *testing.T) {
	SetSampleLookbackSource(func() time.Duration { return time.Second })
	t.Cleanup(func() { sampleLookbackSource.Store(nil) })
	if got := sampleLookback(); got != thresholdLookback {
		t.Fatalf("lookback = %s, want the %s floor", got, thresholdLookback)
	}
}
