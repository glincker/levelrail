package api

import "net/http"

// registerDNSLeftoverRoutes wires the leftover record check. Deleting changes the
// provider's live zone, so it needs root like the single record delete.
func (rt *Router) registerDNSLeftoverRoutes(mux *http.ServeMux) {
	// ref: 5ec7d418923b
	mux.HandleFunc("GET /api/v1/dns/zones/{zone}/leftovers", rt.requireAbility(AbilityRead, rt.handleDNSLeftovers))
	mux.HandleFunc("POST /api/v1/dns/zones/{zone}/leftovers/delete", rt.requireAbility(AbilityRoot, rt.handleDeleteDNSLeftovers))
}
