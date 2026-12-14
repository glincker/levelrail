package api

import "net/http"

// registerCloudflareTunnelRoutes lists the Cloudflare tunnel routes. All are root only and audited;
// the token reveal, deletes and hostname removals need step-up.
func (rt *Router) registerCloudflareTunnelRoutes(mux *http.ServeMux) {
	// ref: 4c3feab870db
	// Lists the account tunnels with connectors, public hostnames and whether Levelrail created each.
	mux.HandleFunc("GET /api/v1/cloudflare/tunnels", rt.requireAbility(AbilityRoot, rt.handleListCloudflareTunnels))
	// Creates a tunnel and returns the connector start commands once; dry run returns the plan.
	mux.HandleFunc("POST /api/v1/cloudflare/tunnels", rt.requireAbility(AbilityRoot, rt.handleCreateCloudflareTunnel))
	// Returns the connector start commands again; needs step-up because they carry the token.
	mux.HandleFunc("GET /api/v1/cloudflare/tunnels/{id}/run", rt.requireAbility(AbilityRoot, rt.handleGetCloudflareTunnelRun))
	// Deletes a tunnel and its Levelrail CNAMEs; answers 409 while a connector is up unless force=true, and needs step-up.
	mux.HandleFunc("DELETE /api/v1/cloudflare/tunnels/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteCloudflareTunnel))
	// Replaces the public hostnames of a tunnel, with automatic proxied CNAMEs; dry run returns the diff.
	mux.HandleFunc("PUT /api/v1/cloudflare/tunnels/{id}/hostnames", rt.requireAbility(AbilityRoot, rt.handlePutCloudflareTunnelHostnames))
	// Returns the live tunnel status and its connectors.
	mux.HandleFunc("GET /api/v1/cloudflare/tunnels/{id}/status", rt.requireAbility(AbilityRoot, rt.handleGetCloudflareTunnelStatus))
}
