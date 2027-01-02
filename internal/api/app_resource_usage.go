package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
)

// One LatestByMetric call per entry, each a single indexed query, not one per app.
var resourceUsageMetrics = []string{
	"cpu_percent",
	"memory_usage_bytes",
	"memory_limit_bytes",
	"network_rx_bytes",
	"network_tx_bytes",
	"disk_read_bytes",
	"disk_write_bytes",
}

// Fields are omitted, not zero, when telemetry has never recorded that metric for the app.
type appResourceUsageResource struct {
	Name             string   `json:"name"`
	CPUPercent       *float64 `json:"cpu_percent,omitempty"`
	MemoryUsageBytes *float64 `json:"memory_usage_bytes,omitempty"`
	MemoryLimitBytes *float64 `json:"memory_limit_bytes,omitempty"`
	NetworkRxBytes   *float64 `json:"network_rx_bytes,omitempty"`
	NetworkTxBytes   *float64 `json:"network_tx_bytes,omitempty"`
	DiskReadBytes    *float64 `json:"disk_read_bytes,omitempty"`
	DiskWriteBytes   *float64 `json:"disk_write_bytes,omitempty"`
	// Kind is "app" or "database", set only for ?include=databases.
	Kind string `json:"kind,omitempty"`
}

const (
	usageKindApp      = "app"
	usageKindDatabase = "database"
)

// handleAppResourceUsage returns every app in one call, so the dashboard avoids per-app fetches.
// Apps with no samples yet are included with absent fields, not dropped.
// ?include=databases appends the databases the caller can read and sets kind on every row.
func (rt *Router) handleAppResourceUsage(w http.ResponseWriter, r *http.Request) {
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}
	// Keyed per router so routers sharing a process never serve each other's cached list.
	all, err := rt.expensiveRead(r.Context(), fmt.Sprintf("app-resource-usage:%p", rt), func(ctx context.Context) (any, error) {
		return rt.computeAppResourceUsage(ctx)
	})
	if err != nil {
		rt.internalError(w, "api: app resource usage: list apps failed", err)
		return
	}
	canSee, err := rt.scopedAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: app resource usage: visibility", err)
		return
	}
	out := []appResourceUsageResource{}
	for _, u := range all.([]appResourceUsageResource) {
		if canSee(u.Name) {
			out = append(out, u)
		}
	}
	if slices.Contains(strings.Split(r.URL.Query().Get("include"), ","), "databases") {
		dbs, err := rt.databaseResourceUsage(r)
		if err != nil {
			rt.internalError(w, "api: app resource usage: databases", err)
			return
		}
		for i := range out {
			out[i].Kind = usageKindApp
		}
		out = append(out, dbs...)
	}
	writeJSON(w, http.StatusOK, out)
}

// databaseResourceUsage returns the usage of the databases this caller can read.
func (rt *Router) databaseResourceUsage(r *http.Request) ([]appResourceUsageResource, error) {
	if rt.databases == nil {
		return nil, nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		return nil, err
	}
	dbs, err = rt.scopedDatabases(r, dbs)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(dbs))
	for _, d := range dbs {
		if canSee(d.Name) {
			names = append(names, d.Name)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	out := rt.latestResourceUsage(r.Context(), "database:", names)
	for i := range out {
		out[i].Kind = usageKindDatabase
	}
	return out, nil
}

// computeAppResourceUsage is unscoped so one cached result serves every caller, who then filter by visibility.
func (rt *Router) computeAppResourceUsage(ctx context.Context) ([]appResourceUsageResource, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(svcs))
	for _, svc := range svcs {
		names = append(names, svc.Name)
	}
	return rt.latestResourceUsage(ctx, "service:", names), nil
}

// latestResourceUsage joins the newest sample of each metric to names, sorted by name.
func (rt *Router) latestResourceUsage(ctx context.Context, prefix string, names []string) []appResourceUsageResource {
	byName := make(map[string]*appResourceUsageResource, len(names))
	for _, n := range names {
		byName[n] = &appResourceUsageResource{Name: n}
	}
	for _, metric := range resourceUsageMetrics {
		samples, err := rt.latestByMetric(ctx, metric)
		if err != nil {
			// A failing metric query must not blank out the metrics that succeeded.
			rt.logger.Warn("api: app resource usage: query metric failed", slog.String("metric", metric), slog.String("error", err.Error()))
			continue
		}
		for _, s := range samples {
			name, ok := strings.CutPrefix(s.ResourceID, prefix)
			if !ok {
				continue // another kind of resource
			}
			usage, tracked := byName[name]
			if !tracked {
				continue // stale telemetry, or not in names
			}
			value := s.Value
			switch metric {
			case "cpu_percent":
				usage.CPUPercent = &value
			case "memory_usage_bytes":
				usage.MemoryUsageBytes = &value
			case "memory_limit_bytes":
				usage.MemoryLimitBytes = &value
			case "network_rx_bytes":
				usage.NetworkRxBytes = &value
			case "network_tx_bytes":
				usage.NetworkTxBytes = &value
			case "disk_read_bytes":
				usage.DiskReadBytes = &value
			case "disk_write_bytes":
				usage.DiskWriteBytes = &value
			}
		}
	}

	out := make([]appResourceUsageResource, 0, len(byName))
	for _, usage := range byName {
		out = append(out, *usage)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })

	return out
}
