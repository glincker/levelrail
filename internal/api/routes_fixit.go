package api

import "net/http"

func (rt *Router) registerFixitRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/fixes", rt.requireAbility(AbilityRead, rt.handleListFixes))
	mux.HandleFunc("POST /api/v1/fixes/{id}/preview", rt.requireAbility(AbilityRead, rt.handlePreviewFix))
	mux.HandleFunc("GET /api/v1/fixes/standing", rt.requireAbility(AbilityRead, rt.handleListFixStanding))
	// A standing approval lets a fix change the host unattended, so only root grants it.
	mux.HandleFunc("PUT /api/v1/fixes/standing", rt.requireAbility(AbilityRoot, rt.handleSetFixStanding))
	// Fixes prune Docker data, write settings and re-verify host state, so AbilityRoot.
	mux.HandleFunc("POST /api/v1/fixes/{id}/apply", rt.requireAbility(AbilityRoot, rt.handleApplyFix))
}
