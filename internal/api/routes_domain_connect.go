package api

import "net/http"

func (rt *Router) registerDomainConnectRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/domains/{domain}/dns/connect/start", rt.requireAbility(AbilityRoot, rt.handleDomainConnectStart))
	mux.HandleFunc("GET /api/v1/domains/dns/connect/return", rt.requireAbility(AbilityRoot, rt.handleDomainConnectReturn))
	mux.HandleFunc("GET /api/v1/domains/{domain}/dns/connect/status", rt.requireAbility(AbilityRoot, rt.handleDomainConnectStatus))
}
