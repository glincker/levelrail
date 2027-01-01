package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const nodeAppUsageBuckets = 60

// NodeAppUsagePoint is one bucket of one app's usage.
type NodeAppUsagePoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// NodeAppUsageApp is one app's CPU and memory on this server over time.
type NodeAppUsageApp struct {
	App              string              `json:"app"`
	MemoryBytes      float64             `json:"memory_bytes"`
	CPUPercent       float64             `json:"cpu_percent"`
	MemoryLimitBytes int64               `json:"memory_limit_bytes"`
	CPU              []NodeAppUsagePoint `json:"cpu"`
	Memory           []NodeAppUsagePoint `json:"memory"`
}

// NodeAppUsageResponse is GET /api/v1/nodes/{id}/app-usage, biggest memory user first.
type NodeAppUsageResponse struct {
	Apps []NodeAppUsageApp `json:"apps"`
}

// handleNodeAppUsage handles GET /api/v1/nodes/{id}/app-usage. memory_bytes and
// cpu_percent are each app's newest bucket. Apps the caller cannot read are left out.
func (rt *Router) handleNodeAppUsage(w http.ResponseWriter, r *http.Request) {
	// ref: 558b2fee28f6
	rt.presence.Touch()
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	local := id == localNodeLabel || id == rt.usageLocalID() || rt.isLocalNode(id)
	if !local {
		if _, err := rt.nodes.GetNode(ctx, id); errors.Is(err, store.ErrNodeNotFound) {
			writeError(w, http.StatusNotFound, "node not found")
			return
		} else if err != nil {
			rt.internalError(w, "api: node app usage: load node", err, slog.String("node_id", id))
			return
		}
	}
	from, to, err := parseNodeMetricsRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	step, err := parseStep(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if step <= 0 {
		step = max(to.Sub(from)/nodeAppUsageBuckets, time.Minute)
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: node app usage: visibility", err)
		return
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: node app usage: list apps", err)
		return
	}

	out := NodeAppUsageResponse{Apps: []NodeAppUsageApp{}}
	for _, svc := range services {
		onNode := svc.NodeID == id
		if local {
			onNode = rt.isLocalNode(svc.NodeID) || svc.NodeID == rt.usageLocalID()
		}
		if !onNode || !canSee(svc.Name) {
			continue
		}
		row := NodeAppUsageApp{App: svc.Name}
		if svc.Resources != nil {
			row.MemoryLimitBytes = svc.Resources.MemoryBytes
		}
		row.CPU = rt.nodeAppSeries(ctx, svc.Name, telemetry.MetricCPUPercent, from, to, step)
		row.Memory = rt.nodeAppSeries(ctx, svc.Name, telemetry.MetricMemoryUsageBytes, from, to, step)
		if len(row.CPU) == 0 && len(row.Memory) == 0 {
			continue
		}
		if n := len(row.CPU); n > 0 {
			row.CPUPercent = row.CPU[n-1].Value
		}
		if n := len(row.Memory); n > 0 {
			row.MemoryBytes = row.Memory[n-1].Value
		}
		out.Apps = append(out.Apps, row)
	}
	slices.SortFunc(out.Apps, func(x, y NodeAppUsageApp) int {
		if x.MemoryBytes != y.MemoryBytes {
			if x.MemoryBytes > y.MemoryBytes {
				return -1
			}
			return 1
		}
		return strings.Compare(x.App, y.App)
	})
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) nodeAppSeries(ctx context.Context, app, metric string, from, to time.Time, step time.Duration) []NodeAppUsagePoint {
	samples, err := rt.telemetry.QueryMetrics(ctx, resourceIDForApp(app), metric, from, to)
	if err != nil {
		rt.logger.Warn("api: node app usage: query failed", slog.String("app", app), slog.String("metric", metric), slog.Any("error", err))
	}
	points := telemetry.Aggregate(samples, from, step)
	out := make([]NodeAppUsagePoint, len(points))
	for i, p := range points {
		out[i] = NodeAppUsagePoint{Timestamp: p.Timestamp, Value: p.Value}
	}
	return out
}
