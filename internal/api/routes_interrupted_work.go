package api

import "net/http"

// The list leaves out every app the caller cannot see, so team members may read it.
func init() {
	// ref: 165d58e988c4
	tenantRoutes["GET /api/v1/recovery/interrupted"] = true
}

func (rt *Router) registerInterruptedWorkRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/recovery/interrupted", rt.requireAbility(AbilityRead, rt.handleListInterruptedWork))
	mux.HandleFunc("GET /api/v1/apps/{name}/interrupted-work", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetInterruptedWork))
	// AbilityRoot like the move and the volume restore it finishes: both replace all files of a volume.
	mux.HandleFunc("POST /api/v1/apps/{name}/interrupted-work", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleResolveInterruptedWork))
}
