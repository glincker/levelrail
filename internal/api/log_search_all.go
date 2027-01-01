package api

import (
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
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

type allLogHit struct {
	app, source string
	e           telemetry.LogEntry
}

type allLogHits struct {
	hits                      []allLogHit
	total                     int
	appsSearched, appsSkipped int
	truncated                 bool
	to                        time.Time
}

// handleSearchAllLogs searches the log lines of every app the caller can read
// over one time range and returns the newest matches across apps, each tagged
// with its app. It covers whatever the telemetry sources hold (stored history
// and live), and an app the caller cannot read is never touched. ?source=
// adds node or hub activity, which only root may ask for.
func (rt *Router) handleSearchAllLogs(w http.ResponseWriter, r *http.Request) {
	// ref: 6334864db77c
	lim := rt.runtimeSettings.LogSearchAllLimits(r.Context())
	found, ok := rt.collectAllLogs(w, r, "search all logs", lim, lim.MaxRows)
	if !ok {
		return
	}
	resp := allLogsResponse{Entries: []allLogEntryResource{}, Total: found.total, AppsSearched: found.appsSearched, AppsSkipped: found.appsSkipped, Truncated: found.truncated}
	for _, h := range found.hits {
		resp.Entries = append(resp.Entries, allLogEntryResource{App: h.app, Source: h.source, logEntryResource: toLogEntryResource(h.e)})
	}
	writeJSON(w, http.StatusOK, resp)
}

// collectAllLogs is the one scope and filter path for search and export, so an
// export can never see more than a search. It writes the error response itself.
// Each sink sees every match, including the ones the row limit drops.
func (rt *Router) collectAllLogs(w http.ResponseWriter, r *http.Request, op string, lim runtimesettings.LogSearchAllLimits, maxRows int, sinks ...func(telemetry.LogEntry)) (allLogHits, bool) {
	var out allLogHits
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return out, false
	}
	from, to, err := parseTimeRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return out, false
	}
	if to.Sub(from) > lim.MaxWindow {
		writeError(w, http.StatusBadRequest, "time range exceeds the cross-app search window of "+lim.MaxWindow.String())
		return out, false
	}
	qp := r.URL.Query()
	query := qp.Get("q")
	if err := telemetry.ValidateLogSearch(query); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return out, false
	}
	minLevel, err := parseLevelParam(qp.Get("level"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return out, false
	}
	limit := maxRows
	if raw := qp.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return out, false
		}
		limit = min(n, maxRows)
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
		return out, false
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: "+op+": scope", err)
		return out, false
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: "+op+": list apps", err)
		return out, false
	}
	names := make([]string, 0, len(svcs))
	for _, s := range svcs {
		if canRead(s.Name) && (len(wanted) == 0 || wanted[s.Name]) {
			names = append(names, s.Name)
		}
	}
	sort.Strings(names)
	out.to = to
	if !sources[logSourceApp] {
		names = nil
	}
	if len(names) > lim.MaxApps {
		out.appsSkipped = len(names) - lim.MaxApps
		out.truncated = true
		names = names[:lim.MaxApps]
	}

	var hits []allLogHit
	if sources[logSourceNode] {
		for _, h := range rt.searchNodeLogs(r, from, to, query, minLevel) {
			hits = append(hits, allLogHit{h.label, logSourceNode, h.e})
		}
	}
	if sources[logSourceHub] {
		for _, e := range rt.searchHubActivity(r, from, to, query, minLevel, limit) {
			hits = append(hits, allLogHit{"hub", logSourceHub, e})
		}
	}
	if sources[logSourceLAN] {
		for _, h := range rt.searchSyslog(r, from, to, query, minLevel) {
			hits = append(hits, allLogHit{h.label, logSourceLAN, h.e})
		}
	}
	see := func(e telemetry.LogEntry) {
		for _, sink := range sinks {
			sink(e)
		}
	}
	for _, h := range hits {
		see(h.e)
	}
	out.total = len(hits)
	for _, name := range names {
		entries, err := rt.telemetry.QueryLogs(r.Context(), resourceIDForApp(name), from, to, query)
		if err != nil && len(entries) == 0 {
			rt.logger.Warn("api: "+op+": app skipped", slog.String("error", err.Error()), slog.String("name", name))
			out.appsSkipped++
			continue
		}
		out.appsSearched++
		for _, e := range filterLogsByLevel(entries, minLevel) {
			see(e)
			hits = append(hits, allLogHit{name, logSourceApp, e})
			out.total++
		}
		// Keep memory near the row limit instead of holding every app's matches.
		if len(hits) > 2*limit {
			hits = newestLogHits(hits, limit)
		}
	}
	out.hits = newestLogHits(hits, limit)
	if out.total > limit {
		out.truncated = true
	}
	return out, true
}

// newestLogHits sorts hits newest first and keeps at most limit of them,
// clearing the dropped ones so their lines can be freed.
func newestLogHits(hits []allLogHit, limit int) []allLogHit {
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].e.Timestamp.After(hits[j].e.Timestamp) })
	if len(hits) > limit {
		clear(hits[limit:])
		hits = hits[:limit]
	}
	return hits
}
