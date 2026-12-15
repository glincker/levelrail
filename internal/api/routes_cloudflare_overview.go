package api

import "net/http"

// registerCloudflareOverviewRoutes lists the hub overview route. It needs only the read ability; each section is filtered by the caller's own cloudflare.view standing.
func (rt *Router) registerCloudflareOverviewRoutes(mux *http.ServeMux) {
	// ref: f7ca7f38b61f
	// Returns the hub overview: connection health, open drift by kind, protection posture, expiring certificates and the latest activity; sections the caller cannot see come back empty.
	mux.HandleFunc("GET /api/v1/cloudflare/overview", rt.requireAbility(AbilityRead, rt.hubRead("overview", rt.handleGetCloudflareOverview)))
}
