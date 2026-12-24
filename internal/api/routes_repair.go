package api

import "net/http"

func (rt *Router) registerRepairRoutes(mux *http.ServeMux) {
	// ref: eae0a9803f2d
	mux.HandleFunc("GET /api/v1/apps/{name}/repairs", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListRepairs))
	mux.HandleFunc("GET /api/v1/apps/{name}/repairs/{id}", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetRepair))
	mux.HandleFunc("POST /api/v1/apps/{name}/repairs", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleOpenRepair))
	// Approving also needs whatever ability each change needs, checked by the route that makes it.
	mux.HandleFunc("POST /api/v1/apps/{name}/repairs/{id}/approve", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleApproveRepair))
	mux.HandleFunc("POST /api/v1/apps/{name}/repairs/{id}/close", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCloseRepair))
	mux.HandleFunc("GET /api/v1/apps/{name}/repo-fix", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleRepoFixPreview))
	mux.HandleFunc("POST /api/v1/apps/{name}/repo-fix/pull-request", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleRepoFixOpenPR))
}
