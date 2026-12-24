package api

import "net/http"

// The feed filters every item by the caller's own access, so team members may read it.
func init() {
	// ref: 880575b09128
	tenantRoutes["GET /api/v1/recovery"] = true
}

// registerRecoveryRoutes wires the read-only list of work that failed in a time window.
func (rt *Router) registerRecoveryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/recovery", rt.requireAbility(AbilityRead, rt.handleRecovery))
}
