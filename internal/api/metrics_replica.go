package api

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

type replicaSeries struct {
	Replica int           `json:"replica"`
	Points  []metricPoint `json:"points"`
}

// replicaSeriesCap matches the collector's bound, so a read never asks for more slots than are written.
func (rt *Router) replicaSeriesCap(ctx context.Context) int {
	// ref: a96c2632481c
	if rt.runtimeSettings == nil {
		return 10
	}
	return rt.runtimeSettings.Int(ctx, runtimesettings.KeyMetricsMaxReplicaSeries)
}

func (rt *Router) replicaMetrics(ctx context.Context, resourceID, metric string, from, to time.Time, step time.Duration) ([]replicaSeries, error) {
	var out []replicaSeries
	for i := range rt.replicaSeriesCap(ctx) {
		samples, err := rt.telemetry.QueryMetrics(ctx, resourceID, telemetry.ReplicaMetric(metric, i), from, to)
		if err != nil && len(samples) == 0 {
			return nil, err
		}
		if len(samples) > 0 {
			out = append(out, replicaSeries{Replica: i, Points: toMetricPoints(telemetry.Aggregate(samples, from, step))})
		}
	}
	return out, nil
}
