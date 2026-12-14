package api

import "net/http"

// registerCloudflareGrantRoutes lists the grant routes. Any signed in caller reaches the gate; the handlers
// then need root or a cloudflare.share grant, and never hand out more than the caller holds.
func (rt *Router) registerCloudflareGrantRoutes(mux *http.ServeMux) {
	// ref: 9a8ab18ec8c0
	// Lists the team grants (filter by team_id or scope) with the action catalog; root sees all, a sharer sees the scopes it shares.
	mux.HandleFunc("GET /api/v1/cloudflare/grants", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleListCloudflareGrants))
	// Grants a team actions on a scope; dry run returns the plan. A sharer can only pass on actions it holds there.
	mux.HandleFunc("POST /api/v1/cloudflare/grants", rt.requireAbilityDecided(AbilityWriteSensitive, allowAnyAuthenticated, rt.handleCreateCloudflareGrant))
	// Returns the caller's root flag and effective actions per scope, for gating the UI; never 404.
	mux.HandleFunc("GET /api/v1/cloudflare/grants/me", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetCloudflareGrantsMe))
	// Changes the actions or expiry of a grant, under the same no-escalation rules as create.
	mux.HandleFunc("PATCH /api/v1/cloudflare/grants/{id}", rt.requireAbilityDecided(AbilityWriteSensitive, allowAnyAuthenticated, rt.handlePatchCloudflareGrant))
	// Removes a grant; needs root or cloudflare.share on its scope.
	mux.HandleFunc("DELETE /api/v1/cloudflare/grants/{id}", rt.requireAbilityDecided(AbilityWriteSensitive, allowAnyAuthenticated, rt.handleDeleteCloudflareGrant))
}
