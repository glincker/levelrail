package api

import "net/http"

func (rt *Router) registerLANAddressRoutes(mux *http.ServeMux) {
	// ref: 4fab0c9a7a82
	// Says whether the server's private address changed and what that broke.
	mux.HandleFunc("GET /api/v1/network/lan-address", rt.requireAbility(AbilityRead, rt.handleGetLANAddress))
	// Previews the fix, and with confirm rewrites local DNS records and accepts the new address.
	mux.HandleFunc("POST /api/v1/network/lan-address/apply", rt.requireAbility(AbilityRoot, rt.handleApplyLANAddress))
}
