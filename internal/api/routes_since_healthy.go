package api

import "net/http"

func (rt *Router) registerSinceHealthyRoutes(mux *http.ServeMux) {
	// ref: b677ce63f226
	// What was recorded as changing since the app last worked, oldest first.
	mux.HandleFunc("GET /api/v1/apps/{name}/since-healthy", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppSinceHealthy))
}
