package api

import "net/http"

func (rt *Router) registerChangeGuardRoutes(mux *http.ServeMux) {
	// ref: 0a463bafdd54
	// Verdict only on the last config change: read, never reverts.
	mux.HandleFunc("GET /api/v1/apps/{name}/change-guard", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppChangeGuard))
}
