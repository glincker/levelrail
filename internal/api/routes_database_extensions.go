package api

import "net/http"

// registerDatabaseExtensionsRoutes mounts the Postgres extension manager. A cascade drop
// is gated to the sensitive write ability inside the handler.
func (rt *Router) registerDatabaseExtensionsRoutes(mux *http.ServeMux) {
	// ref: 2df8661e9cd9
	mux.HandleFunc("GET /api/v1/databases/{name}/extensions", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleListDatabaseExtensions))
	mux.HandleFunc("PUT /api/v1/databases/{name}/extensions/{ext}", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleEnableDatabaseExtension))
	mux.HandleFunc("DELETE /api/v1/databases/{name}/extensions/{ext}", rt.requireAbilityForResource(AbilityWrite, databaseResourceFromPath, rt.handleDisableDatabaseExtension))
}
