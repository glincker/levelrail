package api

import "net/http"

func (rt *Router) registerAccessSetupRoutes(mux *http.ServeMux) {
	// ref: cf8aa69b3dc6
	mux.HandleFunc("GET /api/v1/setup/access", rt.requireAbility(AbilityRead, rt.handleGetAccessSetup))
	mux.HandleFunc("PUT /api/v1/setup/access", rt.requireAbility(AbilityRoot, rt.handleUpdateAccessSetup))
	mux.HandleFunc("POST /api/v1/setup/access/apply", rt.requireAbility(AbilityRoot, rt.handleApplyAccessSetup))
}
