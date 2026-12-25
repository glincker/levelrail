package api

import "net/http"

// The list is filtered by the caller's own access, so team members may read it.
func init() {
	// ref: b9afa607d117
	tenantRoutes["GET /api/v1/storage/unsaved-data"] = true
}

// registerUnsavedDataRoutes wires the check for files that only live in an app's container.
func (rt *Router) registerUnsavedDataRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/storage/unsaved-data", rt.requireAbility(AbilityRead, rt.handleListUnsavedData))
	mux.HandleFunc("GET /api/v1/apps/{name}/unsaved-data", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetUnsavedData))
	// What keeping the files would do. Changes nothing.
	mux.HandleFunc("GET /api/v1/apps/{name}/unsaved-data/plan", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handlePlanKeepUnsavedData))
	// Stops the app, copies the files into a new volume and starts it again.
	mux.HandleFunc("POST /api/v1/apps/{name}/unsaved-data/keep", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleKeepUnsavedData))
}
