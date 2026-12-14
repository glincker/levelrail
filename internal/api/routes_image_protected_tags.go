package api

import "net/http"

// registerImageProtectedTagRoutes wires the tag patterns retention and prune never remove.
func (rt *Router) registerImageProtectedTagRoutes(mux *http.ServeMux) {
	// ref: 131276b6e8ff
	// Lists the protected image tag patterns.
	mux.HandleFunc("GET /api/v1/images/protected-tags", rt.requireAbility(AbilityRead, rt.handleListImageProtectedTags))
	// Protects an image tag pattern from retention and prune.
	mux.HandleFunc("POST /api/v1/images/protected-tags", rt.requireAbility(AbilityWrite, rt.handleAddImageProtectedTag))
	// Stops protecting an image tag pattern.
	mux.HandleFunc("DELETE /api/v1/images/protected-tags", rt.requireAbility(AbilityWrite, rt.handleDeleteImageProtectedTag))
}
