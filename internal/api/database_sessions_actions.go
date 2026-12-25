package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/dbsessions"
)

type databaseSessionActionRequest struct {
	// Started is the start token from the list, so a reused id is never acted on.
	Started string `json:"started"`
	// StatementID is the statement shown in the list; a cancel needs it, so it never stops a later one.
	StatementID string `json:"statement_id"`
	DryRun      bool   `json:"dry_run"`
}

type databaseSessionActionResponse struct {
	Action  string             `json:"action"`
	Session dbsessions.Session `json:"session"`
	Done    bool               `json:"done"`
	// SameAppBlocking is set when the same app is a root blocker again after an end.
	SameAppBlocking bool `json:"same_app_blocking"`
}

// handleCancelDatabaseSession handles POST /api/v1/databases/{name}/sessions/{pid}/cancel: it stops the running statement.
func (rt *Router) handleCancelDatabaseSession(w http.ResponseWriter, r *http.Request) {
	// ref: 554054336585
	rt.actOnDatabaseSession(w, r, dbsessions.ActionCancel)
}

// handleEndDatabaseSession handles POST /api/v1/databases/{name}/sessions/{pid}/end: it closes the connection.
func (rt *Router) handleEndDatabaseSession(w http.ResponseWriter, r *http.Request) {
	rt.actOnDatabaseSession(w, r, dbsessions.ActionEnd)
}

func (rt *Router) actOnDatabaseSession(w http.ResponseWriter, r *http.Request, action string) {
	pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 64)
	if err != nil || pid <= 0 {
		writeError(w, http.StatusBadRequest, "session id must be a positive number")
		return
	}
	var req databaseSessionActionRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Started == "" {
		writeError(w, http.StatusBadRequest, "started is required: send the start time shown in the session list")
		return
	}
	if action == dbsessions.ActionCancel && req.StatementID == "" {
		writeError(w, http.StatusBadRequest, "statement_id is required to cancel: send the one shown in the session list")
		return
	}
	sc, ok := rt.databaseSessionsTarget(w, r)
	if !ok {
		return
	}
	name := sc.desired.Name
	resp := databaseSessionActionResponse{Action: action}
	ref := dbsessions.Ref{ID: pid, Started: req.Started, Statement: req.StatementID}
	// Statement text belongs to the list, which needs query access.
	sc.opts.StatementChars = 0
	if req.DryRun {
		if resp.Session, err = dbsessions.Find(r.Context(), sc.target, sc.opts, action, ref); err != nil {
			rt.writeSessionError(w, r, name, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	// The audit row names the action and id only, never statement text.
	noteStatement(r, "", fmt.Sprintf("%s session %d", action, pid), 0)
	resp.Session, err = dbsessions.Act(r.Context(), sc.target, sc.opts, action, ref)
	viewerOverviews.invalidate(name)
	if err != nil {
		rt.writeSessionError(w, r, name, err)
		return
	}
	resp.Done = true
	rt.logger.Info("api: database session stopped", slog.String("database", name), slog.String("action", action), slog.Int64("pid", pid))
	if action == dbsessions.ActionEnd {
		// A client can reconnect and block again; a failed second read only loses that hint.
		if after, err := dbsessions.List(r.Context(), sc.target, sc.opts); err == nil {
			diag := dbsessions.Diagnose(after, dbsessions.Thresholds{})
			resp.SameAppBlocking = diag.Status == dbsessions.StatusBlocked && diag.Root != nil &&
				diag.Root.ID != pid && diag.Root.AppName() == resp.Session.AppName()
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
