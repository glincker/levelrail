package api

import "net/http"

func (rt *Router) registerCloudflareHubRoutes(mux *http.ServeMux) {
	// ref: d8a1a385ae1b
	// ref: 5b1e0c7a93d2
	// Returns the Cloudflare token connection: type, expiry, the feature matrix and the recommended permissions, never the token.
	mux.HandleFunc("GET /api/v1/cloudflare", rt.requireAbility(AbilityRoot, rt.handleGetCloudflareHub))
	// Validates a Cloudflare API token, stores it in the secrets manager and records what it can do.
	mux.HandleFunc("PUT /api/v1/cloudflare", rt.requireAbility(AbilityRoot, rt.handlePutCloudflareHub))
	// Re-runs the read-only inspection of the stored Cloudflare token.
	mux.HandleFunc("POST /api/v1/cloudflare/recheck", rt.requireAbility(AbilityRoot, rt.handleRecheckCloudflareHub))
	// Disconnects Cloudflare and deletes the stored token.
	mux.HandleFunc("DELETE /api/v1/cloudflare", rt.requireAbility(AbilityRoot, rt.handleDeleteCloudflareHub))
}
