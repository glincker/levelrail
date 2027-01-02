package api

import "net/http"

func (rt *Router) registerCloudflareHubRoutes(mux *http.ServeMux) {
	// ref: d8a1a385ae1b
	// ref: 5b1e0c7a93d2
	// Returns the Cloudflare token connection: type, expiry, the feature matrix and the recommended permissions, never the token.
	mux.HandleFunc("GET /api/v1/cloudflare", rt.requireAbility(AbilityRoot, rt.handleGetCloudflareHub))
	// Validates a Cloudflare API token, stores it in the secrets manager and records what it can do.
	mux.HandleFunc("PUT /api/v1/cloudflare", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handlePutCloudflareHub)))
	// Re-runs the read-only inspection of the stored Cloudflare token.
	mux.HandleFunc("POST /api/v1/cloudflare/recheck", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRecheckCloudflareHub)))
	// Rolls the stored user token's value at Cloudflare and stores the new one; answers 409 when the token cannot roll.
	mux.HandleFunc("POST /api/v1/cloudflare/roll", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleRollCloudflareHub)))
	// Disconnects Cloudflare and deletes the stored token.
	mux.HandleFunc("DELETE /api/v1/cloudflare", rt.requireAbility(AbilityRoot, rt.hubWrite(hubInvAll, rt.handleDeleteCloudflareHub)))
	rt.registerCloudflareAccountRoutes(mux)
	rt.registerSandboxBoxRoutes(mux)
	rt.registerCloudflareConsoleRoutes(mux)
	rt.registerCloudflareDNSRoutes(mux)
	rt.registerCloudflareTunnelRoutes(mux)
	rt.registerCloudflareActivityRoutes(mux)
	rt.registerCloudflareCertRoutes(mux)
	rt.registerCloudflareR2Routes(mux)
	rt.registerCloudflareWorkersRoutes(mux)
	rt.registerCloudflareCacheRoutes(mux)
	rt.registerCloudflareSecurityRoutes(mux)
	rt.registerCloudflareOverviewRoutes(mux)
	rt.registerCloudflareTokenRoutes(mux)
	rt.registerCloudflareAccessRoutes(mux)
	rt.registerCloudflareProtectRoutes(mux)
	rt.registerCloudflareGrantRoutes(mux)
	rt.registerProviderHubRoutes(mux)
	rt.registerHetznerHubRoutes(mux)
	rt.registerDigitalOceanHubRoutes(mux)
	rt.registerAWSHubRoutes(mux)
}
