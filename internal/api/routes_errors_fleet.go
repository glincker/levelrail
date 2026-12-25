package api

import "net/http"

// registerErrorsFleetRoutes wires the error inbox across apps. Every handler
// filters by the caller's access, since no app is named in the path.
func (rt *Router) registerErrorsFleetRoutes(mux *http.ServeMux) {
	// ref: 818c27f4d5d8
	mux.HandleFunc("GET /api/v1/observability/errors", rt.requireAbility(AbilityRead, rt.handleListFleetErrors))
	mux.HandleFunc("GET /api/v1/observability/errors/causes", rt.requireAbility(AbilityRead, rt.handleErrorCauses))
	mux.HandleFunc("POST /api/v1/observability/errors/status", rt.requireAbility(AbilityWriteSensitive, rt.handleSetFleetErrorStatus))
}
