package api

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/dataexport"
	"github.com/glincker/levelrail/internal/metrics"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// handleScrapeMetrics serves the Prometheus text exposition at GET /metrics.
// It is gated like every read route: configure Prometheus with a read token
// as authorization.credentials. A caller restricted to some apps only sees
// those apps; databases follow the same rule and nodes are shown only to an
// unrestricted caller. Labels are limited to app, database, node and the
// exporter's own destination name, so cardinality tracks what is deployed.
func (rt *Router) handleScrapeMetrics(w http.ResponseWriter, r *http.Request) {
	if rt.runtimeSettings != nil && !rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyMetricsScrapeEnabled) {
		writeError(w, http.StatusNotFound, "the metrics scrape endpoint is turned off")
		return
	}
	svc, ok := rt.dataExportOrNotImplemented(w)
	if !ok {
		return
	}
	_, _, scope, err := rt.callerScope(r)
	if err != nil {
		rt.internalError(w, "api: scrape metrics: resolve caller scope", err)
		return
	}
	allow := func(kind, name string) bool {
		switch kind {
		case "app":
			return scope.visible(resourcePrefixApp, name)
		case "database":
			return scope.visible(resourcePrefixDatabase, name)
		}
		return !scope.restricted()
	}
	series, err := svc.Series(r.Context(), allow)
	if err != nil {
		rt.logger.Warn("api: scrape metrics: partial result", slog.String("error", err.Error()))
	}
	if scope.restricted() {
		series = dropPlatformSeries(series)
	}
	var buf bytes.Buffer
	if err := dataexport.WritePrometheus(&buf, series); err != nil {
		rt.internalError(w, "api: scrape metrics: render", err)
		return
	}
	if !scope.restricted() {
		p := rt.cpHealth.probe.Load()
		prefix := levelrailMetricPrefix
		if pf, ok := svc.(interface{ MetricPrefix() string }); ok {
			prefix = pf.MetricPrefix()
		}
		if p != nil && p.Lag != nil {
			if err := metrics.WriteReconcileLag(&buf, prefix, p.Lag()); err != nil {
				rt.internalError(w, "api: scrape metrics: render reconcile lag", err)
				return
			}
		}
		if p != nil && p.Reconcile != nil {
			if q := p.Reconcile().Queue; q != nil {
				if err := metrics.WriteReconcileQueue(&buf, prefix, reconcileQueueMetrics(*q)); err != nil {
					rt.internalError(w, "api: scrape metrics: render reconcile queue", err)
					return
				}
			}
		}
	}
	if !scope.restricted() && rt.dbAudit != nil {
		if err := rt.dbAudit.WriteMetrics(&buf, levelrailMetricPrefix); err != nil {
			rt.internalError(w, "api: scrape metrics: render database audit", err)
			return
		}
	}
	if !scope.restricted() {
		if svc := rt.searchService(); svc != nil {
			name := levelrailMetricPrefix + "search_zero_result_queries_total"
			_, _ = fmt.Fprintf(&buf, "# HELP %s Search queries that found nothing, a hint at missing docs or navigation.\n# TYPE %s counter\n%s %d\n", name, name, name, svc.ZeroResults())
		}
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

var resourceLabels = map[string]bool{"app": true, "database": true, "node": true}

// dropPlatformSeries removes series that carry no resource label (platform
// gauges and exporter self metrics), which a restricted caller must not see.
func dropPlatformSeries(in []dataexport.Series) []dataexport.Series {
	out := in[:0:0]
	for _, s := range in {
		if len(s.Labels) == 1 && resourceLabels[s.Labels[0].Name] {
			out = append(out, s)
		}
	}
	return out
}

var exportAuditCSVHeader = []string{
	"id", "time", "actor_type", "actor_id", "actor_name", "ability", "method", "path",
	"status", "remote_addr", "client_kind", "agent_name", "agent_client", "action",
}

// handleExportAuditLog streams the audit log between ?from (inclusive) and
// ?to (exclusive), oldest first, as NDJSON (default) or ?format=csv. Rows
// pass through the same redaction as the streaming export, except
// ?chain=true (ndjson only), which keeps the hashed fields exact.
func (rt *Router) handleExportAuditLog(w http.ResponseWriter, r *http.Request) {
	svc, ok := rt.dataExportOrNotImplemented(w)
	if !ok {
		return
	}
	var from, to time.Time
	for _, p := range []struct {
		name string
		dst  *time.Time
	}{{"from", &from}, {"to", &to}} {
		if raw := r.URL.Query().Get(p.name); raw != "" {
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				writeError(w, http.StatusBadRequest, p.name+" must be an RFC3339 timestamp")
				return
			}
			*p.dst = t
		}
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "ndjson"
	}
	if format != "ndjson" && format != "csv" {
		writeError(w, http.StatusBadRequest, `format must be "ndjson" or "csv"`)
		return
	}

	chain := r.URL.Query().Get("chain") == "true"
	if chain && format != "ndjson" {
		writeError(w, http.StatusBadRequest, "chain=true needs format ndjson")
		return
	}
	var emit func(dataexport.AuditRecord) error
	var finish func() error
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="audit-log.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write(exportAuditCSVHeader)
		emit = func(a dataexport.AuditRecord) error {
			return cw.Write([]string{
				a.ID, a.Time, csvSafe(a.ActorType), csvSafe(a.ActorID), csvSafe(a.ActorName), csvSafe(a.Ability),
				csvSafe(a.Method), csvSafe(a.Path), strconv.Itoa(a.Status), a.RemoteAddr, a.ClientKind,
				csvSafe(a.AgentName), csvSafe(a.AgentClient), csvSafe(a.Action),
			})
		}
		finish = func() error { cw.Flush(); return cw.Error() }
	} else {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Content-Disposition", `attachment; filename="audit-log.ndjson"`)
		enc := json.NewEncoder(w)
		emit = func(a dataexport.AuditRecord) error { return enc.Encode(a) }
		finish = func() error { return nil }
	}
	w.WriteHeader(http.StatusOK)
	stream := svc.StreamAudit
	if chain {
		stream = svc.StreamAuditChain
	}
	if err := stream(r.Context(), from, to, emit); err != nil {
		rt.logger.Warn("api: export audit log failed mid-stream", slog.String("error", err.Error()))
	}
	if err := finish(); err != nil {
		rt.logger.Warn("api: export audit log flush failed", slog.String("error", err.Error()))
	}
}

// reconcileQueueMetrics converts queue stats to the metrics package's own type.
func reconcileQueueMetrics(q reconcile.QueueStats) metrics.ReconcileQueue {
	out := metrics.ReconcileQueue{
		Workers: q.Workers, Depth: q.Depth, InFlight: q.InFlight, SlowPath: q.SlowPath,
		OldestWait: q.OldestWait, ShedTotal: q.ShedTotal,
	}
	for _, k := range q.Kinds {
		out.Kinds = append(out.Kinds, metrics.ReconcileKind{Kind: k.Kind, Depth: k.Depth, InFlight: k.InFlight, OldestWait: k.OldestWait,
			Retries: k.Retries, Dropped: k.Dropped, Parked: k.Parked,
			DurationBounds: reconcile.DurationBounds, DurationCounts: k.DurationCounts, DurationCount: k.DurationCount, DurationSum: k.DurationSum})
	}
	return out
}
