package api

import "net/http"

// registerImageJobRoutes serves one-off jobs that run an image in a project without an app.
// Starting one needs what creating an app from an image needs: write on the project.
func (rt *Router) registerImageJobRoutes(mux *http.ServeMux) {
	// ref: 16951081b654
	mux.HandleFunc("POST /api/v1/projects/{id}/image-jobs", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.idempotent(rt.handleStartImageJob))))
	mux.HandleFunc("GET /api/v1/projects/{id}/image-jobs", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListImageJobs)))
	mux.HandleFunc("GET /api/v1/projects/{id}/image-jobs/{jobId}", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetImageJob)))
	mux.HandleFunc("POST /api/v1/projects/{id}/image-jobs/{jobId}/cancel", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleCancelImageJob)))
}
