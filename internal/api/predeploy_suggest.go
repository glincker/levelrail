package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/appwizard"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

const (
	predeploySuggestTimeout = 30 * time.Second
	predeployReadLimit      = 64 << 10
)

type predeploySuggestResource struct {
	// Current is the pre-deploy command the app runs today.
	Current    string               `json:"current,omitempty"`
	Suggestion *appwizard.Migration `json:"suggestion,omitempty"`
}

// predeploySuggestion reads the app's connected repository and proposes its migration command.
func (rt *Router) predeploySuggestion(w http.ResponseWriter, r *http.Request) (predeploySuggestResource, *store.ServiceHooks, bool) {
	// ref: 34bc0961e2c5
	name := r.PathValue("name")
	var out predeploySuggestResource
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return out, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: predeploy suggest: load app", err, slog.String("name", name))
		return out, nil, false
	}
	if svc.Hooks != nil {
		out.Current = svc.Hooks.PreDeploy
	}
	gs, err := rt.gitSources.GetGitSource(r.Context(), name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return out, svc.Hooks, true
	}
	if err != nil {
		rt.internalError(w, "api: predeploy suggest: load git source", err, slog.String("name", name))
		return out, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), predeploySuggestTimeout)
	defer cancel()
	open := rt.repoLayoutSource
	if open == nil {
		open = apiOnlyRepoLayoutSource
	}
	src, err := open(ctx, gs.RepoURL, gs.Branch, rt.analysisToken(r, gs.RepoURL), rt.repoLayoutHosts(ctx))
	if err == nil {
		var paths []string
		paths, _, err = src.Paths(ctx)
		if err == nil {
			out.Suggestion = appwizard.SuggestMigration(paths, func(p string) (string, bool) {
				b, err := src.Read(ctx, p, predeployReadLimit)
				return string(b), err == nil
			}, strings.Trim(gs.BaseDirectory, "/"))
		}
	}
	if err != nil {
		rt.logger.Warn("api: predeploy suggest: read repository failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "the repository could not be read")
		return out, nil, false
	}
	return out, svc.Hooks, true
}

// handleGetPredeploySuggestion handles GET /api/v1/apps/{name}/predeploy-suggestion.
func (rt *Router) handleGetPredeploySuggestion(w http.ResponseWriter, r *http.Request) {
	out, _, ok := rt.predeploySuggestion(w, r)
	if ok {
		writeJSON(w, http.StatusOK, out)
	}
}

// handleApplyPredeploySuggestion sets the proposed command as the pre-deploy
// hook through the normal app update, so its checks and holds apply. It does not deploy.
func (rt *Router) handleApplyPredeploySuggestion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		// Command must equal the current proposal, so nothing unseen is ever set.
		Command string `json:"command"`
	}
	if !decodeReq(w, r, &req) {
		return
	}
	out, hooks, ok := rt.predeploySuggestion(w, r)
	if !ok {
		return
	}
	if out.Suggestion == nil || out.Suggestion.Command != req.Command {
		writeError(w, http.StatusConflict, "the suggestion changed; read it again")
		return
	}
	if out.Current != "" {
		writeError(w, http.StatusConflict, "the app already has a pre-deploy command")
		return
	}
	next := store.ServiceHooks{}
	if hooks != nil {
		next = *hooks
	}
	next.PreDeploy = req.Command
	path := "/api/v1/apps/" + url.PathEscape(r.PathValue("name"))
	if err := rt.iacDoer(r).Do(r.Context(), http.MethodPut, path, map[string]any{"hooks": next}, nil); err != nil {
		var se *iac.StatusError
		if errors.As(err, &se) {
			writeError(w, se.Status, se.Message)
			return
		}
		rt.internalError(w, "api: predeploy suggest: apply", err)
		return
	}
	out.Current = req.Command
	writeJSON(w, http.StatusOK, out)
}
