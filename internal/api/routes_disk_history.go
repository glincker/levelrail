package api

import "net/http"

// registerDiskHistoryRoutes registers the storage trend feed, AbilityRead like system/status.
func (rt *Router) registerDiskHistoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/system/disk/history", rt.requireAbility(AbilityRead, rt.handleDiskHistory))
	// Disk use per app (images, volumes, logs) and build cache; apps the caller cannot read are left out.
	mux.HandleFunc("GET /api/v1/system/disk/map", rt.requireAbility(AbilityRead, rt.handleDiskMap))
}
