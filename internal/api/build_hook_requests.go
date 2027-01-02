package api

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	envBuildHookRequestsKeep     = "APP_BUILD_HOOK_REQUESTS_KEEP"
	defaultBuildHookRequestsKeep = 50
	maxBuildHookRequestsKeep     = 500
	buildHookRequestIDPrefix     = "bhr_"
)

// gitCommit carries the commit a hook run builds: pin forces it, ref and sha report what was built.
type gitCommit struct {
	pin, ref, sha string
}

type gitCommitKey struct{}

func withGitCommit(ctx context.Context, c *gitCommit) context.Context {
	return context.WithValue(ctx, gitCommitKey{}, c)
}

func gitCommitFrom(ctx context.Context) *gitCommit {
	c, _ := ctx.Value(gitCommitKey{}).(*gitCommit)
	return c
}

type buildHookRequestResource struct {
	ID         string    `json:"id"`
	ReceivedAt time.Time `json:"received_at"`
	Outcome    string    `json:"outcome"`
	Reason     string    `json:"reason,omitempty"`
	Result     string    `json:"result,omitempty"`
	Ref        string    `json:"ref,omitempty"`
	SHA        string    `json:"sha,omitempty"`
	ReplayOf   string    `json:"replay_of,omitempty"`
}

func toBuildHookRequestResource(r store.BuildHookRequest) buildHookRequestResource {
	return buildHookRequestResource{ID: r.ID, ReceivedAt: r.ReceivedAt, Outcome: r.Outcome, Reason: r.Reason,
		Result: r.Result, Ref: r.Ref, SHA: r.SHA, ReplayOf: r.ReplayOf}
}

// saveBuildHookRequest records one call; history is best effort, so a failure only logs and returns an empty ID.
func (rt *Router) saveBuildHookRequest(ctx context.Context, h store.BuildHook, req store.BuildHookRequest) store.BuildHookRequest {
	id, err := randomOpaqueID(buildHookRequestIDPrefix)
	if err == nil {
		req.ID, req.HookID, req.ServiceName, req.ReceivedAt = id, h.ID, h.ServiceName, time.Now().UTC()
		keep := min(envInt(envBuildHookRequestsKeep, defaultBuildHookRequestsKeep), maxBuildHookRequestsKeep)
		err = rt.buildHooks.RecordBuildHookRequest(ctx, req, keep)
	}
	if err != nil {
		rt.logger.Warn("api: build hook: record request failed", slog.String("hook_id", h.ID), slog.String("error", err.Error()))
		req.ID = ""
	}
	return req
}

// buildHookOfApp resolves {id} and answers 404 unless it belongs to the {name} app.
func (rt *Router) buildHookOfApp(w http.ResponseWriter, r *http.Request) (store.BuildHook, bool) {
	name, ok := rt.buildHookApp(w, r)
	if !ok {
		return store.BuildHook{}, false
	}
	h, err := rt.buildHooks.GetBuildHook(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrBuildHookNotFound) || (err == nil && h.ServiceName != name) {
		writeError(w, http.StatusNotFound, "build hook not found")
		return store.BuildHook{}, false
	}
	if err != nil {
		rt.internalError(w, "api: build hook requests: load hook", err, slog.String("name", name))
		return store.BuildHook{}, false
	}
	return h, true
}

// handleListBuildHookRequests lists the recent calls to one deploy hook, newest first, with the outcome of each.
func (rt *Router) handleListBuildHookRequests(w http.ResponseWriter, r *http.Request) {
	h, ok := rt.buildHookOfApp(w, r)
	if !ok {
		return
	}
	reqs, err := rt.buildHooks.ListBuildHookRequests(r.Context(), h.ID)
	if err != nil {
		rt.internalError(w, "api: list build hook requests", err, slog.String("name", h.ServiceName))
		return
	}
	out := make([]buildHookRequestResource, 0, len(reqs))
	for _, q := range reqs {
		out = append(out, toBuildHookRequestResource(q))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleRunBuildHookRequest runs an accepted request again on the same branch and commit, filed under the caller.
func (rt *Router) handleRunBuildHookRequest(w http.ResponseWriter, r *http.Request) {
	h, ok := rt.buildHookOfApp(w, r)
	if !ok {
		return
	}
	old, err := rt.buildHooks.GetBuildHookRequest(r.Context(), h.ID, r.PathValue("request"))
	if errors.Is(err, store.ErrBuildHookRequestNotFound) {
		writeError(w, http.StatusNotFound, "request not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: run build hook request: load", err, slog.String("name", h.ServiceName))
		return
	}
	if old.Outcome != store.BuildHookRequestAccepted {
		writeError(w, http.StatusConflict, "only an accepted request can run again")
		return
	}
	if old.Ref != "" {
		h.Branch = old.Ref
	}
	// The run builds the pinned commit, which the branch may have left since; with no ref at all it is the app's own branch.
	if ref := cmp.Or(old.SHA, h.Branch); ref != "" && rt.refuseBindMountRef(w, r, h.ServiceName, ref) {
		return
	}
	ctx, ok := rt.withRequestActor(context.WithoutCancel(r.Context()), r)
	if !ok {
		writeError(w, http.StatusForbidden, "cannot tell who started this deploy")
		return
	}
	if allowed, retry := rt.buildHookLimits().perHook.allow(h.ID); !allowed {
		tooManyBuildHookRequests(w, retry)
		return
	}
	req := rt.saveBuildHookRequest(r.Context(), h, store.BuildHookRequest{Outcome: store.BuildHookRequestAccepted, Result: "triggered", Ref: old.Ref, SHA: old.SHA, ReplayOf: old.ID})
	if err := rt.buildHooks.RecordBuildHookTrigger(r.Context(), h.ID, "triggered", time.Now()); err != nil {
		rt.logger.Warn("api: build hook: record trigger failed", slog.String("hook_id", h.ID), slog.String("error", err.Error()))
	}
	go rt.runBuildHook(ctx, h, buildHookPayload{}, req.ID, &gitCommit{pin: old.SHA, ref: old.Ref, sha: old.SHA})
	writeJSON(w, http.StatusAccepted, toBuildHookRequestResource(req))
}
