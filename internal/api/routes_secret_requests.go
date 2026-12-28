package api

import "net/http"

// registerSecretRequestRoutes serves "ask someone for a secret". The /public routes are open by design:
// the 256 bit token is the credential, they are rate limited per client address and a miss is a uniform 404.
func (rt *Router) registerSecretRequestRoutes(mux *http.ServeMux) {
	// ref: 77964d8e8214
	// Creating a link lets its holder write those secrets, so it needs the ability that writing them needs.
	mux.HandleFunc("POST /api/v1/apps/{name}/secret-requests", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleCreateSecretRequest))
	mux.HandleFunc("GET /api/v1/apps/{name}/secret-requests", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListSecretRequests))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/secret-requests/{id}", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleRevokeSecretRequest))
	// GET only describes the request; POST stores the values and uses the link up.
	mux.HandleFunc("GET /public/secret-requests/{token}", rt.handleSecretRequestInfo)
	mux.HandleFunc("POST /public/secret-requests/{token}", rt.handleFulfillSecretRequest)
}
