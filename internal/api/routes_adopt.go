package api

import "net/http"

// registerAdoptRoutes registers read-only discovery of unmanaged containers. It reads the whole host, so root only.
func (rt *Router) registerAdoptRoutes(mux *http.ServeMux) {
	// ref: c1ab608243f6
	mux.HandleFunc("GET /api/v1/migration/adopt/discovery", rt.requireAbility(AbilityRoot, rt.handleAdoptDiscovery))
	mux.HandleFunc("GET /api/v1/migration/adopt/folders", rt.requireAbility(AbilityRoot, rt.handleAdoptFolderScan))
	mux.HandleFunc("POST /api/v1/migration/adopt/folders/apply", rt.requireAbility(AbilityRoot, rt.handleAdoptFolderApply))
	mux.HandleFunc("POST /api/v1/migration/adopt/in-place", rt.requireAbility(AbilityRoot, rt.handleAdoptInPlace))
	mux.HandleFunc("GET /api/v1/migration/adopt/in-place/export", rt.requireAbility(AbilityRoot, rt.handleAdoptInPlaceExport))
}
