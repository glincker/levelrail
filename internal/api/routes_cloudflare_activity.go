package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareActivityRoutes lists the hub activity feed routes. Both are root or a matching team grant reads.
func (rt *Router) registerCloudflareActivityRoutes(mux *http.ServeMux) {
	// ref: 57241a8640dc
	// Lists hub activity from Levelrail audit, sync runs and Cloudflare audit logs, filtered by zone, action, by, result and time.
	mux.HandleFunc("GET /api/v1/cloudflare/activity", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleListCloudflareActivity))
	// Streams the same filtered feed as csv or ndjson, capped by a runtime setting.
	mux.HandleFunc("GET /api/v1/cloudflare/activity/export", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleExportCloudflareActivity))
	// Lists the caller's saved activity filters.
	mux.HandleFunc("GET /api/v1/cloudflare/activity/filters", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleListCloudflareActivityFilters))
	// Saves one named activity filter for the caller; past the per user cap it answers 409 limit_reached.
	mux.HandleFunc("POST /api/v1/cloudflare/activity/filters", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleCreateCloudflareActivityFilter))
	// Deletes one of the caller's own saved filters; another user's id is 404.
	mux.HandleFunc("DELETE /api/v1/cloudflare/activity/filters/{id}", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleDeleteCloudflareActivityFilter))
	// Returns one activity entry with its source detail; ids start with a_, s_ or c_.
	mux.HandleFunc("GET /api/v1/cloudflare/activity/{id}", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleGetCloudflareActivity))
}
