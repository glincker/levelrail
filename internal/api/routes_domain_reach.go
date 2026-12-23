package api

import "net/http"

// The domain is a query value, checked against app visibility in the handler.
func (rt *Router) registerDomainReachRoutes(mux *http.ServeMux) {
	// ref: 17f4a97d115a
	mux.HandleFunc("GET /api/v1/domains/reach", rt.requireAbility(AbilityRead, rt.handleGetDomainReach))
	mux.HandleFunc("PUT /api/v1/domains/reach", rt.requireAbility(AbilityRoot, rt.handleSetDomainReach))
	mux.HandleFunc("POST /api/v1/ingress/reach-check", rt.requireAbility(AbilityRoot, rt.handleCheckIngressReach))
	mux.HandleFunc("GET /api/v1/ingress/forwarding", rt.requireAbility(AbilityReadSensitive, rt.handleGetIngressForwarding))
}
