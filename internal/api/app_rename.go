package api

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/apprename"
	"github.com/glincker/levelrail/internal/store"
)

// handleAppRenamePlan handles GET /api/v1/apps/{name}/rename-plan?to=NEW and changes nothing.
func (rt *Router) handleAppRenamePlan(w http.ResponseWriter, r *http.Request) {
	name, to := r.PathValue("name"), strings.TrimSpace(r.URL.Query().Get("to"))
	if to == "" {
		writeError(w, http.StatusBadRequest, "to is required")
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: rename plan: load app failed", err, slog.String("name", name))
		return
	}
	_, terr := rt.apps.GetDesiredService(r.Context(), to)
	if terr != nil && !errors.Is(terr, store.ErrServiceNotFound) {
		rt.internalError(w, "api: rename plan: check name failed", terr, slog.String("name", to))
		return
	}
	hasGit := false
	if rt.gitSources != nil {
		gs, gerr := rt.gitSources.GetGitSource(r.Context(), name)
		hasGit = gerr == nil && gs != nil
	}
	writeJSON(w, http.StatusOK, apprename.Build(*svc, to, terr == nil, hasGit))
}
