package api

import "net/http"

// registerAppLinksRoutes gates links like notes: reads at read, edits at the app edit level.
func (rt *Router) registerAppLinksRoutes(mux *http.ServeMux) {
	// ref: f8123de3c433
	// Operator links shown with an app, https only.
	mux.HandleFunc("GET /api/v1/apps/{name}/links", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppLinks))
	// Adds one operator link to an app.
	mux.HandleFunc("POST /api/v1/apps/{name}/links", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleAddAppLink))
	// Removes one operator link from an app.
	mux.HandleFunc("DELETE /api/v1/apps/{name}/links/{id}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeleteAppLink))
}
