package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/webhook"
)

type committerNotifyStore interface {
	CommitterNotifyEnabled(ctx context.Context, app string) (bool, error)
	SetCommitterNotify(ctx context.Context, app string, on bool) error
	RecordCommitAuthor(ctx context.Context, app, sha, email string) error
}

type committerNotifyResource struct {
	Enabled bool `json:"enabled"`
}

// recordPushAuthor remembers the pusher of an opted-in app's head commit.
func (rt *Router) recordPushAuthor(ctx context.Context, app string, ev webhook.PushEvent) {
	// ref: 58f960059ce8
	st, ok := rt.apps.(committerNotifyStore)
	if !ok || ev.HeadAuthorEmail == "" {
		return
	}
	if err := st.RecordCommitAuthor(ctx, app, ev.After, ev.HeadAuthorEmail); err != nil {
		rt.logger.Warn("api: committer notify: record failed", slog.String("app", app), slog.String("error", err.Error()))
	}
}

func (rt *Router) committerStore(w http.ResponseWriter, r *http.Request) (committerNotifyStore, string, bool) {
	svc, ok := rt.repairApp(w, r)
	if !ok {
		return nil, "", false
	}
	st, ok := rt.apps.(committerNotifyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "committer mail is not available on this control plane")
		return nil, "", false
	}
	return st, svc.Name, true
}

// handleGetCommitterNotify handles GET /api/v1/apps/{name}/committer-notify.
func (rt *Router) handleGetCommitterNotify(w http.ResponseWriter, r *http.Request) {
	st, app, ok := rt.committerStore(w, r)
	if !ok {
		return
	}
	on, err := st.CommitterNotifyEnabled(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: committer notify: read failed", err)
		return
	}
	writeJSON(w, http.StatusOK, committerNotifyResource{Enabled: on})
}

// handlePutCommitterNotify turns failed deploy mail to the commit author on or off for an app.
func (rt *Router) handlePutCommitterNotify(w http.ResponseWriter, r *http.Request) {
	var req committerNotifyResource
	if !decodeReq(w, r, &req) {
		return
	}
	st, app, ok := rt.committerStore(w, r)
	if !ok {
		return
	}
	if err := st.SetCommitterNotify(r.Context(), app, req.Enabled); err != nil {
		rt.internalError(w, "api: committer notify: save failed", err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}
