package api

import "net/http"

// registerAdoptRoutes registers read-only discovery of unmanaged containers. It reads the whole host, so root only.
func (rt *Router) registerAdoptRoutes(mux *http.ServeMux) {
	// ref: c1ab608243f6
	mux.HandleFunc("GET /api/v1/migration/adopt/discovery", rt.requireAbility(AbilityRoot, rt.handleAdoptDiscovery))
}
