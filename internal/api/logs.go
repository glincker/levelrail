package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/telemetry"
)

type logEntryResource struct {
	Timestamp  time.Time `json:"timestamp"`
	Stream     string    `json:"stream"`
	Message    string    `json:"message"`
	Structured bool      `json:"structured"`
	// FieldsJSON is Message's parsed JSON as a raw string when
	// Structured is true, empty otherwise, so a frontend log viewer
	// can render a structured line without re-parsing
	// Message itself. Passed through verbatim rather than re-encoded:
	// it's already valid JSON text (telemetry.LogEntry.FieldsJSON's own
	// contract), and json.Marshal would otherwise escape it as a string
	// instead of embedding it as a JSON value.
	FieldsJSON json.RawMessage `json:"fields,omitempty"`
	// Level is the detected log level, empty when the line carries none.
	Level string `json:"level,omitempty"`
	// Container is the id of the container that wrote the line.
	Container string `json:"container,omitempty"`
	// Process is web or a worker's name, set for apps with workers while the
	// container still exists.
	Process string `json:"process,omitempty"`
	// Count, First and Last are set only on a collapsed run of identical
	// lines (collapse=1); Timestamp then equals First.
	Count int       `json:"count,omitempty"`
	First time.Time `json:"first,omitzero"`
	Last  time.Time `json:"last,omitzero"`
}

// logContainer is one container seen in a log query, with its line count.
type logContainer struct {
	ID      string `json:"id"`
	Count   int    `json:"count"`
	Process string `json:"process,omitempty"`
}

// logsResponse is the log query result. Total counts the entries that
// matched the time window, q and level before limit trimmed them.
type logsResponse struct {
	Entries []logEntryResource `json:"entries"`
	Total   int                `json:"total"`
	// Containers lists every container that matched before the container
	// filter applied, so a viewer can offer the choices.
	Containers []logContainer `json:"containers"`
}

const (
	logOrderNewest    = "newest"
	logOrderRelevance = "relevance"
)

// handleQueryLogs returns an app's log lines, filtered by time and text.
//
// handleQueryLogs handles GET /api/v1/apps/{name}/logs; see
// queryResourceLogs for the shared implementation.
func (rt *Router) handleQueryLogs(w http.ResponseWriter, r *http.Request) {
	if q := r.URL.Query(); q.Has(helperKindInit) || q.Has(helperKindSidecar) {
		rt.handleHelperLogs(w, r)
		return
	}
	rt.queryResourceLogs(w, r, rt.lookupAppResource, "query logs", "app")
}

// queryResourceLogs is the shared body behind handleQueryLogs and
// handleQueryDatabaseLogs (database_logs.go): resolve name via lookup,
// then apply the same query params to both resource kinds (from/to
// RFC3339, same default window as handleQueryMetrics; q, a full-text
// search phrase, empty meaning every log line in range per
// telemetry.QueryLogs' own "empty query" contract; level, a minimum
// level; limit, keep only the newest N matches). opName and noun feed
// the log lines and 404 message so an app 404 reads "app not found" and
// a database 404 reads "database not found".
func (rt *Router) queryResourceLogs(w http.ResponseWriter, r *http.Request, lookup resourceLookup, opName, noun string) {
	if rt.telemetry == nil {
		writeError(w, http.StatusNotImplemented, "telemetry is not configured on this control plane")
		return
	}

	name := r.PathValue("name")

	resourceID, found, err := lookup(r.Context(), name)
	if !found && err == nil {
		writeError(w, http.StatusNotFound, noun+" not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: "+opName+": load "+noun+" failed", err, slog.String("name", name))
		return
	}

	from, to, err := parseTimeRange(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	query := r.URL.Query().Get("q")
	if err := telemetry.ValidateLogSearch(query); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	minLevel, err := parseLevelParam(r.URL.Query().Get("level"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit, err := parseLimitParam(r.URL.Query().Get("limit"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	fieldFilters, err := telemetry.ParseFieldFilters(r.URL.Query()["field"])
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	stream := r.URL.Query().Get("stream")
	if stream != "" && stream != "stdout" && stream != "stderr" {
		writeError(w, http.StatusBadRequest, "stream must be stdout or stderr")
		return
	}
	container := r.URL.Query().Get("container")
	collapse := r.URL.Query().Get("collapse") == "1"
	order := r.URL.Query().Get("order")
	if order != "" && order != logOrderNewest && order != logOrderRelevance {
		writeError(w, http.StatusBadRequest, "order must be newest or relevance")
		return
	}

	entries, err := rt.telemetry.QueryLogs(r.Context(), resourceID, from, to, query)
	if err != nil {
		if len(entries) == 0 {
			rt.internalError(w, "api: "+opName+" failed", err, slog.String("name", name))
			return
		}
		// Same partial-result handling as handleQueryMetrics: a
		// federated query with some data back is a warning, not a
		// failure, per ADR 008.
		rt.logger.Warn("api: "+opName+": partial result", slog.String("error", err.Error()), slog.String("name", name))
	}

	if sig := r.URL.Query().Get("signature"); sig != "" {
		entries = logsHaveSignature(entries, sig)
	}
	entries = filterLogsByLevel(entries, minLevel)
	entries = filterLogs(entries, stream, fieldFilters)
	containers := countLogContainers(entries)
	if container != "" {
		entries = filterLogsByContainer(entries, container)
	}
	total := len(entries)
	var runs []collapsedLog
	if collapse {
		runs = collapseLogs(entries)
		// Trim the runs themselves so each kept entry still lines up with its run.
		if (order != logOrderRelevance || strings.TrimSpace(query) == "") && limit > 0 && len(runs) > limit {
			runs = runs[len(runs)-limit:]
		}
		entries = entries[:0:0]
		for _, c := range runs {
			entries = append(entries, c.entry)
		}
	}
	if order == logOrderRelevance && strings.TrimSpace(query) != "" {
		entries = telemetry.RankLogsByRelevance(entries, query)
		if limit > 0 && len(entries) > limit {
			entries = entries[:limit]
		}
	} else if !collapse && limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}

	var out []logEntryResource
	if collapse {
		out = collapsedResources(entries, runs)
	} else {
		out = make([]logEntryResource, len(entries))
		for i, e := range entries {
			out[i] = toLogEntryResource(e)
		}
	}
	if noun == "app" && len(entries) > 0 {
		procs := rt.logProcesses(r.Context(), name)
		for i := range out {
			out[i].Process = procs[out[i].Container]
		}
		for i := range containers {
			containers[i].Process = procs[containers[i].ID]
		}
	}
	writeJSON(w, http.StatusOK, logsResponse{Entries: out, Total: total, Containers: containers})
}

// logProcesses maps the app's live container ids to their process, nil when the
// app has no workers. Best effort: an unreachable node only loses the names.
func (rt *Router) logProcesses(ctx context.Context, name string) map[string]string {
	ps, ok := rt.apps.(processAPIStore)
	if !ok {
		return nil
	}
	procs, err := ps.GetServiceProcesses(ctx, name)
	if err != nil || len(spec.WorkerNames(procs)) == 0 {
		return nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return nil
	}
	states, err := rt.listProcessContainers(ctx, svc)
	if err != nil {
		rt.logger.Warn("api: query logs: process names unavailable", slog.String("name", name), slog.String("error", err.Error()))
		return nil
	}
	out := make(map[string]string, len(states))
	for _, s := range states {
		out[s.ID] = s.process
	}
	return out
}

func toLogEntryResource(e telemetry.LogEntry) logEntryResource {
	r := logEntryResource{
		Timestamp: e.Timestamp,
		Stream:    e.Stream,
		// Rows were masked at ingest; a value registered later is still hidden on read.
		Message:    secretmask.Mask(e.Message),
		Structured: e.Structured,
		Level:      classifyLogLevel(e),
		Container:  e.ContainerID,
	}
	if e.Structured && e.FieldsJSON != "" {
		r.FieldsJSON = json.RawMessage(secretmask.Mask(e.FieldsJSON))
	}
	return r
}

func filterLogs(entries []telemetry.LogEntry, stream string, filters []telemetry.FieldFilter) []telemetry.LogEntry {
	if stream == "" && len(filters) == 0 {
		return entries
	}
	out := entries[:0:0]
	for _, e := range entries {
		if stream != "" && e.Stream != stream {
			continue
		}
		if !telemetry.MatchFieldFilters(e, filters) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func filterLogsByContainer(entries []telemetry.LogEntry, prefix string) []telemetry.LogEntry {
	out := entries[:0:0]
	for _, e := range entries {
		if strings.HasPrefix(e.ContainerID, prefix) {
			out = append(out, e)
		}
	}
	return out
}

func countLogContainers(entries []telemetry.LogEntry) []logContainer {
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.ContainerID]++
	}
	out := make([]logContainer, 0, len(counts))
	for id, n := range counts {
		out = append(out, logContainer{ID: id, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].ID < out[j].ID
	})
	return out
}
