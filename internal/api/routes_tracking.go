package api

import "net/http"

// registerTrackingRoutes wires error tracking and analytics connections. A connection holds an organization wide
// API key, so managing one is root only; app routes go through the app's own gate.
func (rt *Router) registerTrackingRoutes(mux *http.ServeMux) {
	// ref: 0bfb86dfbe78
	mux.HandleFunc("GET /api/v1/tracking/connections", rt.requireAbility(AbilityRoot, rt.handleListTrackingConnections))
	mux.HandleFunc("POST /api/v1/tracking/connections", rt.requireAbility(AbilityRoot, rt.handleCreateTrackingConnection))
	mux.HandleFunc("DELETE /api/v1/tracking/connections/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteTrackingConnection))
	mux.HandleFunc("POST /api/v1/tracking/connections/{id}/test", rt.requireAbility(AbilityRoot, rt.handleTestTrackingConnection))
	mux.HandleFunc("GET /api/v1/tracking/connections/{id}/projects", rt.requireAbility(AbilityRoot, rt.handleListTrackingProjects))
	mux.HandleFunc("GET /api/v1/apps/{name}/tracking", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppTracking))
	mux.HandleFunc("POST /api/v1/apps/{name}/tracking", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleAttachAppTracking))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/tracking/{id}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDetachAppTracking))
	mux.HandleFunc("POST /api/v1/apps/{name}/tracking/{id}/test", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleTestAppTracking))
}
