package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/dbviewer"
)

type databaseRowEditRequest struct {
	Changes []dbviewer.RowChange `json:"changes"`
	// DryRun returns the SQL for review and changes nothing.
	DryRun bool `json:"dry_run,omitempty"`
	// Confirm must equal the database name unless DryRun is set.
	Confirm string `json:"confirm,omitempty"`
}

type databaseRowEditResponse struct {
	Applied    bool     `json:"applied"`
	Statements []string `json:"statements"`
	Updated    int      `json:"updated"`
	Inserted   int      `json:"inserted"`
	Deleted    int      `json:"deleted"`
	// ReferencedBy names tables with foreign keys to a table that loses rows; undo does not restore theirs.
	ReferencedBy string `json:"referenced_by,omitempty"`
	// Undo holds the changes that restore the edited rows, to be sent to this same route.
	Undo []dbviewer.RowChange `json:"undo,omitempty"`
}

// handleEditDatabaseRows updates, inserts and deletes rows of one table in one transaction, or
// with dry_run only returns the SQL. It needs root and the database name, like query/write.
func (rt *Router) handleEditDatabaseRows(w http.ResponseWriter, r *http.Request) {
	target, desired, ok := rt.viewerTarget(w, r, false)
	if !ok {
		return
	}
	var req databaseRowEditRequest
	r.Body = http.MaxBytesReader(w, r.Body, int64(target.Limits.MaxBytes+queryBodyMargin))
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "the changes are too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !req.DryRun && req.Confirm != desired.Name {
		writeError(w, http.StatusBadRequest, "confirm must equal the database name to change rows")
		return
	}
	schema, table := r.PathValue("schema"), r.PathValue("table")
	plan, err := target.PlanRowEdit(r.Context(), schema, table, req.Changes)
	if err != nil {
		rt.writeViewerError(w, "api: database row edit plan failed", desired.Name, err)
		return
	}
	resp := databaseRowEditResponse{Statements: plan.Statements, ReferencedBy: plan.ReferencedBy}
	for _, c := range req.Changes {
		switch c.Op {
		case dbviewer.RowUpdate:
			resp.Updated++
		case dbviewer.RowInsert:
			resp.Inserted++
		case dbviewer.RowDelete:
			resp.Deleted++
		}
	}
	// Only the table and the counts reach the trail and the log, never a value.
	summary := fmt.Sprintf("edit rows: %d updated, %d inserted, %d deleted", resp.Updated, resp.Inserted, resp.Deleted)
	if req.DryRun {
		noteStatement(r, plan.Fingerprint, "review "+summary, 0)
		writeJSON(w, http.StatusOK, resp)
		return
	}
	noteStatement(r, plan.Fingerprint, summary, 0)
	undo, err := target.ApplyRowEdit(r.Context(), plan)
	viewerOverviews.invalidate(desired.Name)
	status := http.StatusOK
	switch {
	case errors.Is(err, dbviewer.ErrRowChanged):
		status = http.StatusConflict
	case errors.Is(err, dbviewer.ErrOutcomeUnknown):
		// Not 408: clients may resend that on their own, and the edit may already be in.
		status = http.StatusBadGateway
		if errors.Is(err, dbviewer.ErrTimeout) {
			status = http.StatusGatewayTimeout
		}
	case err != nil:
		status = queryErrorStatus(err)
	default:
		noteStatement(r, plan.Fingerprint, summary, len(req.Changes))
	}
	rt.recordWriteAuditPath(r, desired.Name,
		"/tables/"+url.PathEscape(schema)+"/"+url.PathEscape(table)+"/rows/edit#"+plan.Fingerprint, status)
	rt.logger.Info("api: database rows edit", slog.String("database", desired.Name),
		slog.String("fingerprint", plan.Fingerprint), slog.Int("changes", len(req.Changes)), slog.Int("status", status))
	switch {
	case status == http.StatusConflict:
		writeCodedError(w, status, "row_changed", err.Error())
	case errors.Is(err, dbviewer.ErrOutcomeUnknown):
		rt.logger.Warn("api: database row edit outcome unknown", slog.String("database", desired.Name), slog.String("error", err.Error()))
		writeCodedError(w, status, "outcome_unknown", dbviewer.ErrOutcomeUnknown.Error())
	case err != nil:
		rt.writeViewerError(w, "api: database row edit failed", desired.Name, err)
	default:
		resp.Applied, resp.Undo = true, undo
		writeJSON(w, http.StatusOK, resp)
	}
}
