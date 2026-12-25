package api

import "net/http"

// registerSecretReuseRoutes serves the reused secret finder. Finding is a POST: it takes a
// password proof and leaves an audit row. Closed to tenants and to agent tokens.
func (rt *Router) registerSecretReuseRoutes(mux *http.ServeMux) {
	// ref: 268d76441806
	// Lists secrets that hold the same value, names only.
	mux.HandleFunc("POST /api/v1/secrets/reuse", rt.requireAbility(AbilityReadSensitive, rt.handleFindSecretReuse))
	// Moves equal copies to one shared secret, or plans it.
	mux.HandleFunc("POST /api/v1/secrets/reuse/share", rt.requireAbility(AbilityWriteSensitive, rt.handleShareReusedSecret))
	// Gives every copy of a group one new value, or plans it.
	mux.HandleFunc("POST /api/v1/secrets/reuse/replace", rt.requireAbility(AbilityWriteSensitive, rt.handleReplaceReusedSecret))
}
