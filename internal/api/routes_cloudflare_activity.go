package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerCloudflareActivityRoutes lists the hub activity feed routes. Both are root or a matching team grant reads.
func (rt *Router) registerCloudflareActivityRoutes(mux *http.ServeMux) {
	// ref: 57241a8640dc
	// Lists hub activity from Levelrail audit, sync runs and Cloudflare audit logs; format=csv exports it.
	mux.HandleFunc("GET /api/v1/cloudflare/activity", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleListCloudflareActivity))
	// Returns one activity entry with its source detail; ids start with a_, s_ or c_.
	mux.HandleFunc("GET /api/v1/cloudflare/activity/{id}", rt.requireCloudflareAccess(store.CloudflareActionView, cloudflareAccountScope, rt.handleGetCloudflareActivity))
}
