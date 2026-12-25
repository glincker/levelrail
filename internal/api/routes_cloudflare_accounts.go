package api

import "net/http"

// registerCloudflareAccountRoutes lists the connected account routes. All are root only: a team grant names no account.
func (rt *Router) registerCloudflareAccountRoutes(mux *http.ServeMux) {
	// ref: 88341d64ad67
	// Lists the connected Cloudflare accounts with their last check and zones, never a token.
	mux.HandleFunc("GET /api/v1/cloudflare/accounts", rt.requireAbility(AbilityRoot, rt.handleListCloudflareAccounts))
	// Connects one more Cloudflare account and never replaces one; the first becomes the primary account.
	mux.HandleFunc("POST /api/v1/cloudflare/accounts", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleAddCloudflareAccount)))
	// Renames a connected Cloudflare account.
	mux.HandleFunc("PATCH /api/v1/cloudflare/accounts/{id}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRenameCloudflareAccount)))
	// Removes a connected Cloudflare account and deletes its stored token; no other account takes its place.
	mux.HandleFunc("DELETE /api/v1/cloudflare/accounts/{id}", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRemoveCloudflareAccount)))
}
