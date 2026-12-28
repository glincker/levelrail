package api

import "net/http"

func (rt *Router) registerPortMappingRoutes(mux *http.ServeMux) {
	// ref: cc25235736a6
	// Shows which ports the router forwards to this server.
	mux.HandleFunc("GET /api/v1/network/port-mapping", rt.requireAbility(AbilityRead, rt.handleGetPortMapping))
	// Previews, and with confirm asks the router to forward the web ports. Root: it exposes the server to the internet.
	mux.HandleFunc("POST /api/v1/network/port-mapping", rt.requireAbility(AbilityRoot, rt.handleSetPortMapping))
	// Removes the forwards.
	mux.HandleFunc("DELETE /api/v1/network/port-mapping", rt.requireAbility(AbilityRoot, rt.handleDeletePortMapping))
}
