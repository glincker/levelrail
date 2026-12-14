package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareCacheRoutes lists the hub zone cache routes. Reads need the view action on the zone, writes the edge write action.
func (rt *Router) registerCloudflareCacheRoutes(mux *http.ServeMux) {
	// ref: e8c5fffcc2c6
	// Returns a zone's cache level, browser TTL, development mode, always online, tiered cache and its recent purges from the hub, apps and deploys.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone_id}/cache", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareCacheScope, rt.hubRead("analytics", rt.handleGetCloudflareCache)))
	// Purges a zone's edge cache by exactly one of urls, tags, hosts, prefixes or everything; everything and bulk counts are critical and need step-up, a dry run returns the plan.
	mux.HandleFunc("POST /api/v1/cloudflare/zones/{zone_id}/cache/purge", rt.requireCloudflareAccess(store.CloudflareActionEdgeWrite, cloudflareCacheScope, rt.hubWrite(hubInvEdgeCache, rt.handlePurgeCloudflareCache)))
	// Turns a zone's development mode on or off; Cloudflare switches it off by itself after three hours.
	mux.HandleFunc("PUT /api/v1/cloudflare/zones/{zone_id}/cache/development-mode", rt.requireCloudflareAccess(store.CloudflareActionEdgeWrite, cloudflareCacheScope, rt.hubWrite(hubInvEdgeCache, rt.handlePutCloudflareDevMode)))
	// Returns zone traffic as hourly or daily buckets with totals for a range of at most 30 days; answers 400 invalid_range otherwise.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone_id}/analytics", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareCacheScope, rt.hubRead("analytics", rt.handleGetCloudflareAnalytics)))
	// Serves a zone's own site icon, fetched by the server; the first call answers 404 favicon_pending and starts the fetch, a site without a usable icon answers 404 favicon_unavailable.
	mux.HandleFunc("GET /api/v1/cloudflare/zones/{zone_id}/favicon", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareCacheScope, rt.handleGetCloudflareZoneFavicon))
}
