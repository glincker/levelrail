package api

import "net/http"

// Every row is scoped to its creator, so tenants may call these.
func init() {
	// ref: 435f8cf3f3cc
	tenantRoutes["POST /api/v1/secret-shares"] = true
	tenantRoutes["GET /api/v1/secret-shares"] = true
	tenantRoutes["DELETE /api/v1/secret-shares/{id}"] = true
}

// registerSecretShareRoutes serves one-time share links. The open route is public by design:
// the 256 bit token is the credential, it is rate limited per client address and a miss is a uniform 404.
func (rt *Router) registerSecretShareRoutes(mux *http.ServeMux) {
	// Seals a pasted value or an app secret (reveal checks apply) and returns the link once.
	mux.HandleFunc("POST /api/v1/secret-shares", rt.requireAbility(AbilityWrite, rt.handleCreateSecretShare))
	// The caller's own pending shares, metadata only.
	mux.HandleFunc("GET /api/v1/secret-shares", rt.requireAbility(AbilityWrite, rt.handleListSecretShares))
	// Deletes one of the caller's shares before anyone reads it.
	mux.HandleFunc("DELETE /api/v1/secret-shares/{id}", rt.requireAbility(AbilityWrite, rt.handleRevokeSecretShare))
	// GET only reports existence and expiry, because link previews fetch it; POST consumes.
	mux.HandleFunc("GET /s/{token}", rt.handleShareMetadata)
	mux.HandleFunc("POST /s/{token}", rt.handleOpenSecretShare)
}
