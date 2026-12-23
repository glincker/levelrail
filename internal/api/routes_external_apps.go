package api

import "net/http"

// registerExternalAppRoutes registers stacks another tool runs. Root like adoption: they are the host's own containers.
func (rt *Router) registerExternalAppRoutes(mux *http.ServeMux) {
	// Lists external apps with the live state of their containers.
	mux.HandleFunc("GET /api/v1/external-apps", rt.requireAbility(AbilityRoot, rt.handleListExternalApps))
	// Returns one external app.
	mux.HandleFunc("GET /api/v1/external-apps/{name}", rt.requireAbility(AbilityRoot, rt.handleGetExternalApp))
	// Returns recent output of one container of the app.
	mux.HandleFunc("GET /api/v1/external-apps/{name}/logs", rt.requireAbility(AbilityRoot, rt.handleExternalAppLogs))
	// Starts the app's stopped containers. Nothing is created.
	mux.HandleFunc("POST /api/v1/external-apps/{name}/start", rt.requireAbility(AbilityRoot, rt.handleStartExternalApp))
	// Stops the app's running containers. Nothing is removed.
	mux.HandleFunc("POST /api/v1/external-apps/{name}/stop", rt.requireAbility(AbilityRoot, rt.handleStopExternalApp))
	// Files the app under a project, or under none.
	mux.HandleFunc("PUT /api/v1/external-apps/{name}/project", rt.requireAbility(AbilityRoot, rt.handleSetExternalAppProject))
	// Forgets the app. Its containers keep running.
	mux.HandleFunc("DELETE /api/v1/external-apps/{name}", rt.requireAbility(AbilityRoot, rt.handleReleaseExternalApp))
}
