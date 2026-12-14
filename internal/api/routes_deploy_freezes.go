package api

import "net/http"

func (rt *Router) registerDeployFreezeRoutes(mux *http.ServeMux) {
	// ref: 93199618e208
	// Lists named deploy freezes.
	mux.HandleFunc("GET /api/v1/deploy-freezes", rt.requireAbility(AbilityRead, rt.handleListDeployFreezes))
	// Creates a named deploy freeze, one-off or weekly, for everything, an environment or a list of apps.
	mux.HandleFunc("POST /api/v1/deploy-freezes", rt.requireAbility(AbilityRoot, rt.handleCreateDeployFreeze))
	// Answers which named freeze is active now for an app or environment.
	mux.HandleFunc("GET /api/v1/deploy-freezes/active", rt.requireAbility(AbilityRead, rt.handleActiveDeployFreeze))
	// Returns one named deploy freeze.
	mux.HandleFunc("GET /api/v1/deploy-freezes/{id}", rt.requireAbility(AbilityRead, rt.handleGetDeployFreeze))
	// Replaces one named deploy freeze.
	mux.HandleFunc("PUT /api/v1/deploy-freezes/{id}", rt.requireAbility(AbilityRoot, rt.handleUpdateDeployFreeze))
	// Deletes one named deploy freeze.
	mux.HandleFunc("DELETE /api/v1/deploy-freezes/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteDeployFreeze))
}
