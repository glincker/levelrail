package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/syslogin"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Sources one logs search can cover. Node and hub are root only.
const (
	logSourceApp  = "app"
	logSourceNode = "node"
	logSourceHub  = "hub"
	logSourceLAN  = "syslog"
)

// parseLogSources reads repeated ?source=, defaulting to apps. Asking a
// non-app source without root fails closed instead of silently narrowing.
func (rt *Router) parseLogSources(r *http.Request) (map[string]bool, error) {
	// ref: a46d7f933079
	out := map[string]bool{}
	for _, raw := range r.URL.Query()["source"] {
		for _, s := range strings.Split(raw, ",") {
			switch s = strings.TrimSpace(s); s {
			case "":
			case logSourceApp, logSourceNode, logSourceHub, logSourceLAN:
				out[s] = true
			default:
				return nil, fmt.Errorf("source must be one of app, node, hub, syslog")
			}
		}
	}
	if len(out) == 0 {
		out[logSourceApp] = true
	}
	if (out[logSourceNode] || out[logSourceHub] || out[logSourceLAN]) && !rt.callerIsAdmin(r) {
		return nil, errors.New("node, hub and syslog log sources need the root ability")
	}
	return out, nil
}

// searchSyslog searches lines received from LAN devices, labeled by sender address.
func (rt *Router) searchSyslog(r *http.Request, from, to time.Time, query, minLevel string) []labeledLog {
	entries, err := rt.telemetry.QueryLogs(r.Context(), syslogin.ResourceID, from, to, query)
	if err != nil && len(entries) == 0 {
		rt.logger.Warn("api: search logs: syslog", slog.String("error", err.Error()))
		return nil
	}
	var out []labeledLog
	for _, e := range filterLogsByLevel(entries, minLevel) {
		out = append(out, labeledLog{e.ContainerID, e})
	}
	return out
}

type labeledLog struct {
	label string
	e     telemetry.LogEntry
}

// searchNodeLogs searches the lines stored under each node's resource id.
func (rt *Router) searchNodeLogs(r *http.Request, from, to time.Time, query, minLevel string) []labeledLog {
	if rt.nodes == nil || rt.telemetry == nil {
		return nil
	}
	nodes, err := rt.nodes.ListNodes(r.Context())
	if err != nil {
		rt.logger.Warn("api: search logs: list nodes", slog.String("error", err.Error()))
		return nil
	}
	var out []labeledLog
	for _, n := range nodes {
		entries, err := rt.telemetry.QueryLogs(r.Context(), nodeResourceID(n.ID), from, to, query)
		if err != nil && len(entries) == 0 {
			continue
		}
		for _, e := range filterLogsByLevel(entries, minLevel) {
			out = append(out, labeledLog{n.Name, e})
		}
	}
	return out
}

// searchHubActivity renders recorded hub requests as log lines. Warn and
// above keep only failed requests, since audit rows carry no level.
func (rt *Router) searchHubActivity(r *http.Request, from, to time.Time, query, minLevel string, limit int) []telemetry.LogEntry {
	if rt.auditLog == nil {
		return nil
	}
	filter := store.AuditEntryFilter{
		Search: query, Since: from, Until: to,
		FailedOnly: telemetry.LevelRank(minLevel) >= telemetry.LevelRank("warn") && minLevel != "",
	}
	rows, err := rt.auditLog.ListAuditEntries(r.Context(), limit, nil, filter)
	if err != nil {
		rt.logger.Warn("api: search logs: hub activity", slog.String("error", err.Error()))
		return nil
	}
	out := make([]telemetry.LogEntry, 0, len(rows))
	for _, a := range rows {
		ts, perr := time.Parse(time.RFC3339Nano, a.CreatedAt)
		if perr != nil {
			continue
		}
		out = append(out, telemetry.LogEntry{
			Stream: "audit", Timestamp: ts,
			Message: fmt.Sprintf("%s %s %d by %s", a.Method, a.Path, a.StatusCode, a.ActorName),
		})
	}
	return out
}
