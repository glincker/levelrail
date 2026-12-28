package api

import "net/http"

func (rt *Router) registerAllowHostRoutes(mux *http.ServeMux) {
	// ref: f393156e6be3
	// The domain the running app refuses, and how it can be allowed.
	mux.HandleFunc("GET /api/v1/apps/{name}/allow-host", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetAllowHost))
	mux.HandleFunc("POST /api/v1/apps/{name}/allow-host", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleApplyAllowHost))
}
