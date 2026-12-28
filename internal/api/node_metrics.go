package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// nodeResourceID is the identifier this handler stamps onto the summed,
// computed-on-the-fly series SumAcrossResources returns for
// nodeSummableMetrics, and the real metric_samples resource ID
// cmd/levelrail's HostDiskCollector writes nodeHostMetrics samples
// under directly: unlike the summed metrics, a host disk reading is
// already one real per-node measurement, not an aggregate computed at
// query time.
func nodeResourceID(nodeID string) string {
	return "node:" + nodeID
}

// nodeSummableMetrics is exactly the subset of MetricName
// (web/src/types/metrics.ts) it is honest to sum across every container
// placed on one node. memory_limit_bytes is deliberately excluded: an
// unconstrained container's reported limit is (on typical cgroup
// configurations) approximately the host's total memory, not "0" or
// "unset", so summing it across N containers on the same node would
// multiply that number by N rather than approach host capacity. See
// handleQueryNodeMetrics' own doc comment for the fuller "sum of
// containers, not true host utilization" framing this endpoint commits
// to instead.
var nodeSummableMetrics = map[string]bool{
	"cpu_percent":        true,
	"memory_usage_bytes": true,
	"network_rx_bytes":   true,
	"network_tx_bytes":   true,
	"disk_read_bytes":    true,
	"disk_write_bytes":   true,
}

// nodeHostMetrics are real host-level readings (disk capacity, OS
// package updates, total/available memory), queried directly by this
// node's own resource ID rather than summed across placed services.
// All three collectors run on the control plane's own host only, not
// every node in a multi-node fleet.
var nodeHostMetrics = map[string]bool{
	telemetry.MetricDiskUsedBytes:              true,
	telemetry.MetricDiskTotalBytes:             true,
	telemetry.MetricOSPatchesAvailable:         true,
	telemetry.MetricOSSecurityPatchesAvailable: true,
	telemetry.MetricMemoryTotalBytes:           true,
	telemetry.MetricMemoryAvailableBytes:       true,
	telemetry.MetricHostCPUBusyPercent:         true,
	telemetry.MetricHostCPUStealPercent:        true,
	telemetry.MetricHostCPUCores:               true,
	telemetry.MetricHostDiskBusyPercent:        true,
	telemetry.MetricHostDiskLatencyMS:          true,
	telemetry.MetricHostNetLinkMbps:            true,
	telemetry.MetricHostNetErrorsPerSec:        true,
	telemetry.MetricHostNetDropsPerSec:         true,
}

// nodePlatformMetrics are the control plane and dockerd CPU series, recorded only on the control plane's own node.
var nodePlatformMetrics = map[string]bool{
	telemetry.MetricControlPlaneCPUPercent: true,
	telemetry.MetricDockerdCPUPercent:      true,
}

// nodeMetricsResponse mirrors metricsResponse (metrics.go) plus
// ResourceCount, surfaced so the dashboard can honestly label what
// "total" means here rather than implying a host-level reading: how
// many of the node's placed services actually contributed a sample to
// this response, not how many are placed there in total (a service
// with no running container in range contributes nothing to either
// number).
type nodeMetricsResponse struct {
	Metric        string        `json:"metric"`
	Points        []metricPoint `json:"points"`
	ResourceCount int           `json:"resource_count"`
}

// handleQueryNodeMetrics handles GET /api/v1/nodes/{id}/metrics. Query
// params mirror handleQueryMetrics (metrics.go) exactly: metric
// (required, one of nodeSummableMetrics), from/to (RFC3339, default
// now-1h to now), step (a Go duration string, raw samples if omitted).
//
// What "node-level" means here, spelled out because it is genuinely
// different from what a host monitoring agent would report for most of
// these metrics: nodeSummableMetrics is the sum of internal/telemetry's
// already-collected per-container samples (collector.go) for every
// service currently placed on this node (store.DesiredService.NodeID ==
// id, resolved via ListDesiredServicesByNode), not a read of the host's
// real free/total CPU. nodeHostMetrics' memory figures are a real
// /proc/meminfo reading, but only for the control plane's own host, not
// a remote node (see HostMemoryCollector). Databases are collected now
// (cmd/levelrail's telemetryTargets, see
// database_metrics.go for the per-database query endpoint) but are still
// excluded from this sum: the loop below resolves placed resources via
// ListDesiredServicesByNode, services only, so a database placed on this
// node contributes nothing to the node-level total. Folding it in is a
// real, separate change (a second ListDesiredDatabasesByNode loop plus
// resourceIDForDatabase lookups), not attempted here.
func (rt *Router) handleQueryNodeMetrics(w http.ResponseWriter, r *http.Request) {
	rt.presence.Touch()
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}

	id := r.PathValue("id")
	if _, err := rt.nodes.GetNode(r.Context(), id); errors.Is(err, store.ErrNodeNotFound) {
		writeError(w, http.StatusNotFound, "node not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: query node metrics: load node failed", err, slog.String("node_id", id))
		return
	}

	metric := r.URL.Query().Get("metric")
	if metric == "" {
		writeError(w, http.StatusBadRequest, "metric query parameter is required")
		return
	}
	if !nodeSummableMetrics[metric] && !nodeHostMetrics[metric] && !nodePlatformMetrics[metric] {
		writeError(w, http.StatusBadRequest,
			"metric must be one of cpu_percent, memory_usage_bytes, network_rx_bytes, network_tx_bytes, "+
				"disk_read_bytes, disk_write_bytes, "+telemetry.MetricDiskUsedBytes+", "+telemetry.MetricDiskTotalBytes+", "+telemetry.MetricOSPatchesAvailable+
				", "+telemetry.MetricOSSecurityPatchesAvailable+", "+telemetry.MetricMemoryTotalBytes+", "+telemetry.MetricMemoryAvailableBytes+
				", "+telemetry.MetricHostCPUBusyPercent+", "+telemetry.MetricHostCPUStealPercent+", "+telemetry.MetricHostCPUCores+
				", "+telemetry.MetricControlPlaneCPUPercent+", "+telemetry.MetricDockerdCPUPercent+
				" (memory_limit_bytes cannot be "+
				"honestly summed across containers on one node, see handleQueryNodeMetrics's doc comment)")
		return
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

	if nodePlatformMetrics[metric] {
		resource := telemetry.PlatformCPUResourceID
		if !rt.isLocalNode(id) {
			resource = nodeResourceID(id) // never recorded there, so the series reads empty
		}
		rt.writeNodeHostMetric(w, r, id, resource, metric, from, to, step)
		return
	}
	if nodeHostMetrics[metric] {
		rt.writeNodeHostMetric(w, r, id, nodeResourceID(id), metric, from, to, step)
		return
	}

	services, err := rt.apps.ListDesiredServicesByNode(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: query node metrics: list placed services failed", err, slog.String("node_id", id))
		return
	}

	all, resourceCount := rt.queryPlacedServiceSamples(r.Context(), id, metric, services, from, to)

	summed := telemetry.SumAcrossResources(nodeResourceID(id), metric, all)
	aggregated := telemetry.Aggregate(summed, from, step)
	points := make([]metricPoint, len(aggregated))
	for i, a := range aggregated {
		points[i] = metricPoint{Timestamp: a.Timestamp, Value: a.Value, Count: a.Count}
	}

	writeJSON(w, http.StatusOK, nodeMetricsResponse{Metric: metric, Points: points, ResourceCount: resourceCount})
}

// nodeMetricsRanges are the range presets the node card offers; a preset keeps the URL short and cacheable.
var nodeMetricsRanges = map[string]time.Duration{
	"15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour,
}

// parseNodeMetricsRange adds range=15m|1h|6h|24h|7d on top of from/to; an explicit from wins over range.
func parseNodeMetricsRange(r *http.Request) (time.Time, time.Time, error) {
	from, to, err := parseTimeRange(r)
	if err != nil {
		return from, to, err
	}
	raw := r.URL.Query().Get("range")
	if raw == "" || r.URL.Query().Get("from") != "" {
		return from, to, nil
	}
	d, ok := nodeMetricsRanges[raw]
	if !ok {
		return time.Time{}, time.Time{}, errors.New("range must be one of 15m, 1h, 6h, 24h, 7d")
	}
	return to.Add(-d), to, nil
}

// queryPlacedServiceSamples fans metric out across every service placed on
// this node and concatenates the results. A federated query per service can
// partially fail the same way a single app's own query can (ADR 008); with
// no per-service error detail worth surfacing to the caller (the returned
// resourceCount already tells the frontend how many services contributed),
// a partial failure is logged as a warning here rather than returned as an
// error.
func (rt *Router) queryPlacedServiceSamples(ctx context.Context, nodeID, metric string, services []store.DesiredService, from, to time.Time) ([]telemetry.Sample, int) {
	var all []telemetry.Sample
	resourceCount := 0
	var queryErrCount int
	for _, svc := range services {
		samples, err := rt.telemetry.QueryMetrics(ctx, resourceIDForApp(svc.Name), metric, from, to)
		if err != nil {
			queryErrCount++
		}
		if len(samples) > 0 {
			resourceCount++
			all = append(all, samples...)
		}
	}
	if queryErrCount > 0 {
		rt.logger.Warn("api: query node metrics: partial result",
			slog.String("node_id", nodeID), slog.String("metric", metric), slog.Int("failed_services", queryErrCount))
	}
	return all, resourceCount
}

// writeNodeHostMetric answers a nodeHostMetrics query: unlike the sum-
// across-placed-services path above, this is a direct read of the one
// real sample series HostDiskCollector writes under nodeResourceID(id),
// so there is nothing to fan out or sum. ResourceCount is 1 when the
// range has any data and 0 otherwise, purely so the wire shape matches
// nodeMetricsResponse; the frontend doesn't read it for this metric
// group (NodeMetricsDashboard.tsx never captions a disk chart with a
// container count).
func (rt *Router) writeNodeHostMetric(w http.ResponseWriter, r *http.Request, id, resource, metric string, from, to time.Time, step time.Duration) {
	samples, err := rt.telemetry.QueryMetrics(r.Context(), resource, metric, from, to)
	if err != nil {
		rt.logger.Error("api: query node metrics: host disk query failed",
			slog.String("error", err.Error()), slog.String("node_id", id), slog.String("metric", metric))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	aggregated := telemetry.Aggregate(samples, from, step)
	points := make([]metricPoint, len(aggregated))
	for i, a := range aggregated {
		points[i] = metricPoint{Timestamp: a.Timestamp, Value: a.Value, Count: a.Count}
	}

	resourceCount := 0
	if len(samples) > 0 {
		resourceCount = 1
	}
	writeJSON(w, http.StatusOK, nodeMetricsResponse{Metric: metric, Points: points, ResourceCount: resourceCount})
}
