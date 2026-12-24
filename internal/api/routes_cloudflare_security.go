package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareSecurityRoutes lists the zone security routes. Reads need the view action, writes the edge write action, both on the zone.
func (rt *Router) registerCloudflareSecurityRoutes(mux *http.ServeMux) {
	// ref: 26304cef43b1
	// Returns a zone's ssl mode, always use https, hsts and minimum TLS version.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone_id}/security", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareSSLModeScope, rt.hubRead("security", rt.handleGetCloudflareSecurity)))
	// Changes these settings (dry run returns the diff); weakening, or moving to strict, is critical and needs step-up.
	mux.HandleFunc("PUT /api/v1/cloudflare/zones/{zone_id}/security", rt.requireCloudflareAccess(store.CloudflareActionEdgeWrite, cloudflareSSLModeScope, rt.hubWrite(hubInvSecurity, rt.handlePutCloudflareSecurity)))
}
