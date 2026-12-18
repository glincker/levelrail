package api

import "net/http"

// registerImageSigningRoutes mounts the per-project image signature policy (project_image_signing.go).
func (rt *Router) registerImageSigningRoutes(mux *http.ServeMux) {
	// ref: 2515fa782d1d
	mux.HandleFunc("GET /api/v1/projects/{id}/image-signing", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetImageSigning)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/image-signing", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleSetImageSigning)))
	mux.HandleFunc("POST /api/v1/projects/{id}/image-signing/verify", rt.requireAbility(AbilityWrite, rt.requireProjectAccess(AbilityWrite, rt.handleVerifyImageSigning)))
}
