package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// hostIOWindow is how far back a finding averages, so one spike is not a warning.
const hostIOWindow = 15 * time.Minute

type hostIOMetric struct {
	Metric    string    `json:"metric"`
	Latest    float64   `json:"latest"`
	Average   float64   `json:"average"`
	Threshold int       `json:"threshold,omitempty"`
	Warn      bool      `json:"warn"`
	Values    []float64 `json:"values"`
}

type hostIOResource struct {
	Available bool           `json:"available"`
	Metrics   []hostIOMetric `json:"metrics"`
}

func (rt *Router) registerHostIORoutes(mux *http.ServeMux) {
	// ref: a73ea7c276bb
	// Disk and network interface health of one server, with warnings against the host.io_* settings.
	mux.HandleFunc("GET /api/v1/nodes/{id}/host-io", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeHostIO))
}

func (rt *Router) hostIOThreshold(ctx context.Context, key string) int {
	if key == "" || rt.runtimeSettings == nil {
		return 0
	}
	return rt.runtimeSettings.Int(ctx, key)
}

func (rt *Router) handleGetNodeHostIO(w http.ResponseWriter, r *http.Request) {
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}
	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: host io: load node failed", err, slog.String("node_id", id))
		return
	}
	metrics, err := rt.hostIOMetrics(r.Context(), id, time.Now())
	if err != nil {
		rt.internalError(w, "api: host io: query failed", err, slog.String("node_id", id))
		return
	}
	out := hostIOResource{Metrics: metrics}
	out.Available = len(out.Metrics) > 0
	writeJSON(w, http.StatusOK, out)
}

// hostIOMetrics averages one server's disk and interface samples over hostIOWindow.
func (rt *Router) hostIOMetrics(ctx context.Context, nodeID string, now time.Time) ([]hostIOMetric, error) {
	defs := []struct {
		metric, key string
		below       bool // the link warns when it is slower than the threshold
	}{
		{telemetry.MetricHostDiskBusyPercent, runtimesettings.KeyHostIODiskBusyWarn, false},
		{telemetry.MetricHostDiskLatencyMS, runtimesettings.KeyHostIODiskLatencyWarn, false},
		{telemetry.MetricHostNetLinkMbps, runtimesettings.KeyHostIOMinLinkMbps, true},
		{telemetry.MetricHostNetErrorsPerSec, runtimesettings.KeyHostIONetErrorsWarn, false},
		{telemetry.MetricHostNetDropsPerSec, runtimesettings.KeyHostIONetErrorsWarn, false},
	}
	out := []hostIOMetric{}
	for _, d := range defs {
		samples, err := rt.telemetry.QueryMetrics(ctx, nodeResourceID(nodeID), d.metric, now.Add(-hostIOWindow), now)
		if err != nil {
			return nil, fmt.Errorf("query %s: %w", d.metric, err)
		}
		if len(samples) == 0 {
			continue
		}
		m := hostIOMetric{Metric: d.metric, Threshold: rt.hostIOThreshold(ctx, d.key), Values: make([]float64, len(samples))}
		var sum float64
		for i, s := range samples {
			m.Values[i] = s.Value
			sum += s.Value
		}
		m.Latest, m.Average = samples[len(samples)-1].Value, sum/float64(len(samples))
		if m.Threshold > 0 {
			if d.below {
				m.Warn = m.Latest < float64(m.Threshold)
			} else {
				m.Warn = m.Average >= float64(m.Threshold)
			}
		}
		out = append(out, m)
	}
	return out, nil
}
