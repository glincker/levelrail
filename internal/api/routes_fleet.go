package api

import "net/http"

// Team members may call it: every part is filtered to what they can read.
func init() {
	// ref: 39299a91f7e8
	tenantRoutes["GET /api/v1/fleet/summary"] = true
	tenantRoutes["GET /api/v1/fleet/health"] = true
}

func (rt *Router) registerFleetRoutes(mux *http.ServeMux) {
	// One view of servers, clouds, health, open risks, monthly cost and recent changes, filtered to the caller.
	mux.HandleFunc("GET /api/v1/fleet/summary", rt.requireAbility(AbilityRead, rt.handleFleetSummary))
	// Per app status over 24h or 7d with deploy and alert markers, only for readable apps.
	mux.HandleFunc("GET /api/v1/fleet/health", rt.requireAbility(AbilityRead, rt.handleFleetHealth))
}
