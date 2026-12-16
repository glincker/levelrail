package api

import (
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/nodefailure"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envNodeFailureTimelineLimit    = "APP_NODE_FAILURE_TIMELINE_LIMIT"
	envNodeFailureTimelineMaxLimit = "APP_NODE_FAILURE_TIMELINE_MAX_LIMIT"
	defaultNodeFailureTimelineN    = 50
	defaultNodeFailureTimelineMax  = 200
)

type nodeFailureTimeline struct {
	NodeID string                      `json:"node_id"`
	Events []nodefailure.TimelineEvent `json:"events"`
}

// handleNodeFailureTimeline lists what happened to a failing node over time, newest step first.
func (rt *Router) handleNodeFailureTimeline(w http.ResponseWriter, r *http.Request) {
	// ref: 9bc6b8d742a2
	if rt.auditLog == nil {
		writeError(w, http.StatusNotImplemented, "the audit log is not available")
		return
	}
	id := r.PathValue("id")
	limitCap := envIntDefault(envNodeFailureTimelineMaxLimit, defaultNodeFailureTimelineMax)
	limit := min(envIntDefault(envNodeFailureTimelineLimit, defaultNodeFailureTimelineN), limitCap)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive number")
			return
		}
		limit = min(n, limitCap)
	}
	// The node id is only a substring hint here; exact matching happens on the parsed detail.
	rows, err := rt.auditLog.ListAuditEntries(r.Context(), limitCap, nil, store.AuditEntryFilter{
		Actor: nodefailure.AuditActor, ActionPrefixes: []string{nodefailure.AuditActionPrefix}, Search: id,
	})
	if err != nil {
		rt.internalError(w, "api: node failure timeline failed", err)
		return
	}
	out := nodeFailureTimeline{NodeID: id, Events: []nodefailure.TimelineEvent{}}
	for _, row := range rows {
		if len(out.Events) >= limit {
			break
		}
		ev, node, ok := nodefailure.ParseAuditEvent(row.Action, detailOf(row))
		if !ok || node != id {
			continue
		}
		ev.At = row.CreatedAt
		out.Events = append(out.Events, ev)
	}
	writeJSON(w, http.StatusOK, out)
}

// detailOf recovers the detail text auditSystemEvent stored after "<action>: " in the path.
func detailOf(e store.AuditEntry) string {
	prefix := e.Action + ": "
	if len(e.Path) > len(prefix) && e.Path[:len(prefix)] == prefix {
		return e.Path[len(prefix):]
	}
	return ""
}
