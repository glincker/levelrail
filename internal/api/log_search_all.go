package api

import (
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/telemetry"
)

// Tenants may search: the handler only touches apps callerAppVisibility allows.
func init() {
	tenantRoutes["GET /api/v1/logs/search"] = true
}

type allLogEntryResource struct {
	App string `json:"app"`
	// Source is app, node or hub.
	Source string `json:"source"`
	logEntryResource
}

type allLogsResponse struct {
	Entries      []allLogEntryResource `json:"entries"`
	Total        int                   `json:"total"`
	AppsSearched int                   `json:"apps_searched"`
	AppsSkipped  int                   `json:"apps_skipped"`
	Truncated    bool                  `json:"truncated"`
}

// handleSearchAllLogs searches the log lines of every app the caller can read
// over one time range and returns the newest matches across apps, each tagged
// with its app. It covers whatever the telemetry sources hold (stored history
// and live), and an app the caller cannot read is never touched. ?source=
// adds node or hub activity, which only root may ask for.
func (rt *Router) handleSearchAllLogs(w http.ResponseWriter, r *http.Request) {
	// ref: 6334864db77c
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}
	lim := rt.runtimeSettings.LogSearchAllLimits(r.Context())
	from, to, err := parseTimeRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if to.Sub(from) > lim.MaxWindow {
		writeError(w, http.StatusBadRequest, "time range exceeds the cross-app search window of "+lim.MaxWindow.String())
		return
	}
	qp := r.URL.Query()
	query := qp.Get("q")
	if err := telemetry.ValidateLogSearch(query); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	minLevel, err := parseLevelParam(qp.Get("level"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := lim.MaxRows
	if raw := qp.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = min(n, lim.MaxRows)
	}
	wanted := map[string]bool{}
	for _, a := range qp["app"] {
		if a = strings.TrimSpace(a); a != "" {
			wanted[a] = true
		}
	}

	sources, err := rt.parseLogSources(r)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: search all logs: scope", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: search all logs: list apps", err)
		return
	}
	names := make([]string, 0, len(svcs))
	for _, s := range svcs {
		if canRead(s.Name) && (len(wanted) == 0 || wanted[s.Name]) {
			names = append(names, s.Name)
		}
	}
	sort.Strings(names)
	resp := allLogsResponse{Entries: []allLogEntryResource{}}
	if len(names) > lim.MaxApps {
		resp.AppsSkipped = len(names) - lim.MaxApps
		resp.Truncated = true
		names = names[:lim.MaxApps]
	}

	type hit struct {
		app, source string
		e           telemetry.LogEntry
	}
	var hits []hit
	if !sources[logSourceApp] {
		names = nil
	}
	if sources[logSourceNode] {
		for _, h := range rt.searchNodeLogs(r, from, to, query, minLevel) {
			hits = append(hits, hit{h.label, logSourceNode, h.e})
		}
	}
	if sources[logSourceHub] {
		for _, e := range rt.searchHubActivity(r, from, to, query, minLevel, limit) {
			hits = append(hits, hit{"hub", logSourceHub, e})
		}
	}
	for _, name := range names {
		entries, err := rt.telemetry.QueryLogs(r.Context(), resourceIDForApp(name), from, to, query)
		if err != nil && len(entries) == 0 {
			rt.logger.Warn("api: search all logs: app skipped", slog.String("error", err.Error()), slog.String("name", name))
			resp.AppsSkipped++
			continue
		}
		resp.AppsSearched++
		for _, e := range filterLogsByLevel(entries, minLevel) {
			hits = append(hits, hit{name, logSourceApp, e})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].e.Timestamp.After(hits[j].e.Timestamp) })
	resp.Total = len(hits)
	if len(hits) > limit {
		hits = hits[:limit]
		resp.Truncated = true
	}
	for _, h := range hits {
		resp.Entries = append(resp.Entries, allLogEntryResource{App: h.app, Source: h.source, logEntryResource: toLogEntryResource(h.e)})
	}
	writeJSON(w, http.StatusOK, resp)
}
