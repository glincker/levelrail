package api

import "net/http"

// registerUPSRoutes registers the UPS status, password and restore routes.
func (rt *Router) registerUPSRoutes(mux *http.ServeMux) {
	// ref: 8782481da0c6
	mux.HandleFunc("GET /api/v1/system/ups", rt.requireAbility(AbilityRead, rt.handleGetUPS))
	mux.HandleFunc("PUT /api/v1/system/ups/password", rt.requireAbility(AbilityRoot, rt.handleSetUPSPassword))
	mux.HandleFunc("POST /api/v1/system/ups/restore", rt.requireAbility(AbilityRoot, rt.handleRestoreUPS))
}
