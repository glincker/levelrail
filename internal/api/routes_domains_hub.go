package api

import "net/http"

// registerDomainsHubRoutes wires the one step attach and detach; each checks the app, zone and tunnel grants itself.
func (rt *Router) registerDomainsHubRoutes(mux *http.ServeMux) {
	// ref: 08bb01e23cfa
	mux.HandleFunc("POST /api/v1/domains/attach", rt.requireAbility(AbilityWrite, rt.handleAttachDomain))
	mux.HandleFunc("POST /api/v1/domains/detach", rt.requireAbility(AbilityWrite, rt.handleDetachDomain))
	// Reads one hostname as a single aggregate; each section is scoped to the caller inside the handler.
	mux.HandleFunc("GET /api/v1/domains/{hostname}", rt.requireAbility(AbilityRead, rt.handleGetDomainDetail))
}
