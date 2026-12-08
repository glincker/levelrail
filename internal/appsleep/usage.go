package appsleep

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// Container gauges read to measure what a sleep frees.
const (
	MetricUsageMemory = "memory_usage_bytes"
	MetricUsageCPU    = "cpu_percent"
	// DefaultUsageWindow is used when no runtime setting is wired.
	DefaultUsageWindow = 5 * time.Minute
)

// Usage is an app's measured use; a nil field means no sample, not zero.
type Usage struct {
	MemoryBytes *int64
	CPUPercent  *float64
}

// UsageFromSamples averages the gauges. Samples are a per replica mean, so
// the result is scaled to the whole app.
func UsageFromSamples(memory, cpu []telemetry.Sample, replicas int) Usage {
	// ref: 484f090ced96
	n := float64(max(replicas, 1))
	var out Usage
	if v, ok := meanValue(memory); ok && v > 0 {
		b := int64(v * n)
		out.MemoryBytes = &b
	}
	if v, ok := meanValue(cpu); ok {
		p := v * n
		out.CPUPercent = &p
	}
	return out
}

func meanValue(s []telemetry.Sample) (float64, bool) {
	if len(s) == 0 {
		return 0, false
	}
	var sum float64
	for _, v := range s {
		sum += v.Value
	}
	return sum / float64(len(s)), true
}

// measure reads name's use over the window ending now; a failed read is unknown.
func (s *Scheduler) measure(ctx context.Context, name string, replicas int, now time.Time) Usage {
	if s.Metrics == nil {
		return Usage{}
	}
	window := DefaultUsageWindow
	if s.UsageWindow != nil {
		window = s.UsageWindow(ctx)
	}
	rows, err := s.Metrics.QueryMany(ctx, []string{resourceID(name)}, []string{MetricUsageMemory, MetricUsageCPU}, now.Add(-window), now)
	if err != nil {
		s.Logger.Warn("appsleep: read usage before sleep failed", slog.String("app", name), slog.String("error", err.Error()))
		return Usage{}
	}
	var mem, cpu []telemetry.Sample
	for _, r := range rows {
		switch r.Metric {
		case MetricUsageMemory:
			mem = append(mem, r)
		case MetricUsageCPU:
			cpu = append(cpu, r)
		}
	}
	return UsageFromSamples(mem, cpu, replicas)
}
