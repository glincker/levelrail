package api

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/telemetry"
)

// recentSteal is a node's mean CPU steal over the steal alert window; false when nothing was reported.
func (rt *Router) recentSteal(ctx context.Context, nodeID string) (float64, bool) {
	// ref: daff06d81d10
	if rt.telemetry == nil || nodeID == "" {
		return 0, false
	}
	window := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyCPUAlertStealMinutes)) * time.Minute
	now := time.Now()
	samples, err := rt.telemetry.QueryMetrics(ctx, nodeResourceID(nodeID), telemetry.MetricHostCPUStealPercent, now.Add(-window), now)
	if err != nil {
		rt.logger.Warn("api: read node cpu steal failed", slog.String("node_id", nodeID), slog.String("error", err.Error()))
		return 0, false
	}
	if len(samples) == 0 {
		return 0, false
	}
	var sum float64
	for _, s := range samples {
		sum += s.Value
	}
	return sum / float64(len(samples)), true
}

// reduceForSteal takes stolen time out of a node's measured CPU, since the hypervisor never delivers it.
func reduceForSteal(c placement.Capacity, stealPercent float64, known bool) placement.Capacity {
	if !known || stealPercent <= 0 || !c.CPUMilli.Known {
		return c
	}
	c.CPUMilli = placement.Measured(int64(float64(c.CPUMilli.Value) * (1 - min(stealPercent, 100)/100)))
	return c
}

func (rt *Router) usableCapacity(ctx context.Context, nodeID string) placement.Capacity {
	steal, known := rt.recentSteal(ctx, nodeID)
	return reduceForSteal(rt.nodeCapacity(nodeID), steal, known)
}
