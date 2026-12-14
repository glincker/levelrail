package api

import "net/http"

// registerCloudflareTokenRoutes lists the token manager and registrar routes; both are beta and root only.
func (rt *Router) registerCloudflareTokenRoutes(mux *http.ServeMux) {
	// ref: ca7ca8db43b4
	// Returns the hub's own token with its policies and every API token of the account; token values are never returned.
	mux.HandleFunc("GET /api/v1/cloudflare/tokens", rt.requireAbility(AbilityRoot, rt.hubRead("tokens", rt.handleListCloudflareTokens)))
	// Mints a Cloudflare API token scoped to the account or to zones; critical and needs step-up, a dry run returns the plan, and the value is shown once.
	mux.HandleFunc("POST /api/v1/cloudflare/tokens", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvTokens, rt.handleMintCloudflareToken)))
	// Revokes a Cloudflare API token; critical and needs step-up, the hub's own token answers 409 hub_token_in_use.
	mux.HandleFunc("DELETE /api/v1/cloudflare/tokens/{id}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvTokens, rt.handleRevokeCloudflareToken)))
	// Lists the domains registered through Cloudflare Registrar with expiry, auto renew, lock and privacy (beta).
	mux.HandleFunc("GET /api/v1/cloudflare/registrar/domains", rt.requireAbility(AbilityRoot, rt.hubRead("registrar", rt.handleListCloudflareRegistrar)))
	// Changes auto renew or the transfer lock of a registered domain; turning auto renew off or unlocking is critical and needs step-up (beta).
	mux.HandleFunc("PUT /api/v1/cloudflare/registrar/domains/{name}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvRegistrar, rt.handleUpdateCloudflareRegistrar)))
}
