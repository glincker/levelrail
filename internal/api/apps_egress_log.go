package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// egressLogDefaultLimit is the page size when the caller sends no limit.
const egressLogDefaultLimit = 200

// EgressDryRunLogReader reads the persisted dry run log and its name counters.
type EgressDryRunLogReader interface {
	ListEgressDryRun(ctx context.Context, app string, limit int) ([]store.EgressDryRunRecord, error)
	ListEgressDryRunNames(ctx context.Context, app string, since time.Time) ([]store.EgressDryRunName, error)
}

// EgressDenialReader reads the denied connections the sidecars reported.
type EgressDenialReader interface {
	ListEgressDenials(ctx context.Context, app string, limit int) ([]store.EgressDenial, error)
}

// SetEgressDenials wires the denied connection log; nil leaves the list empty.
func (rt *Router) SetEgressDenials(d EgressDenialReader) { rt.egressDenials = d }

// SetEgressDryRunLog wires the persisted dry run log; nil leaves the route reporting it unavailable.
func (rt *Router) SetEgressDryRunLog(l EgressDryRunLogReader) { rt.egressLog = l }

// SetEgressDryRunFlush wires the writer that saves pending lookups before a report reads them.
func (rt *Router) SetEgressDryRunFlush(flush func(context.Context) error) { rt.egressFlush = flush }

// egressLogResponse is the body of GET /api/v1/apps/{name}/egress-log (read only, beta).
type egressLogResponse struct {
	App            string                     `json:"app"`
	RetentionHours int                        `json:"retention_hours"`
	Message        string                     `json:"message,omitempty"`
	Records        []store.EgressDryRunRecord `json:"records"`
	// Denied lists destinations the egress sidecar dropped; Verdict is deny on each.
	Denied []store.EgressDenial `json:"denied"`
}

func (rt *Router) handleAppEgressLog(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: egress log: load app failed", err, slog.String("name", name))
		return
	}
	limit, err := queryInt(r.URL.Query().Get("limit"), egressLogDefaultLimit)
	if err != nil || limit < 1 {
		writeError(w, http.StatusBadRequest, "limit must be a positive integer")
		return
	}
	limit = min(limit, runtimesettings.DNSEgressLogMaxRowsMax)
	out := egressLogResponse{App: name, Records: []store.EgressDryRunRecord{}, Denied: []store.EgressDenial{}}
	if rt.runtimeSettings != nil {
		out.RetentionHours = rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyDNSQueryLogRetention)
	}
	switch {
	case rt.egressLog == nil:
		out.Message = "the persisted dry run log is not available"
	case out.RetentionHours == 0:
		out.Message = "persistence is off (set dns.query_log_retention_hours above 0)"
	default:
		recs, err := rt.egressLog.ListEgressDryRun(r.Context(), name, limit)
		if err != nil {
			rt.internalError(w, "api: egress log: list failed", err, slog.String("name", name))
			return
		}
		out.Records = recs
	}
	if rt.egressDenials != nil {
		denied, err := rt.egressDenials.ListEgressDenials(r.Context(), name, limit)
		if err != nil {
			rt.internalError(w, "api: egress log: list denied failed", err, slog.String("name", name))
			return
		}
		out.Denied = denied
	}
	writeJSON(w, http.StatusOK, out)
}
