package api

import "net/http"

// registerHubRoutes mounts the hub read. The route needs read; each row is then checked per app.
func (rt *Router) registerHubRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/hub", rt.requireAbility(AbilityRead, rt.handleGetHub))
	// Queue rows are scoped to the caller's apps; runner rows carry counts only.
	mux.HandleFunc("GET /api/v1/hub/queue", rt.requireAbility(AbilityRead, rt.handleGetHubQueue))
}
