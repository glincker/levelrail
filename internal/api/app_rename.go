package api

import (
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apprename"
	"github.com/glincker/levelrail/internal/store"
)

// handleAppRenamePlan handles GET /api/v1/apps/{name}/rename-plan?to=NEW and changes nothing.
func (rt *Router) handleAppRenamePlan(w http.ResponseWriter, r *http.Request) {
	// ref: 663a33fbbd6c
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
	plan := apprename.Build(*svc, to, terr == nil, hasGit)
	all, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: rename plan: list apps failed", err)
		return
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: rename plan: visibility", err)
		return
	}
	for _, other := range all {
		if other.Name == name || other.ProjectID != svc.ProjectID || !canSee(other.Name) {
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(other.Env)) {
			if holdsAppRef(other.Env[key], name) {
				plan.Items = append(plan.Items, apprename.Item{Kind: "app_ref", Name: other.Name, Action: apprename.ActionManual,
					Detail: other.Name + " references this app in " + key + ", change it to the new name"})
			}
		}
	}
	writeJSON(w, http.StatusOK, plan)
}
