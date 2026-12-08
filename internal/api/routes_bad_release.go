package api

import "net/http"

// registerBadReleaseRoutes wires the read-only release comparison.
func (rt *Router) registerBadReleaseRoutes(mux *http.ServeMux) {
	// ref: 7dca57a4b17b

	// Compare the signals of the app's recent releases and name the first one that got clearly worse. Read-only; a correlation, not proof.
	mux.HandleFunc("GET /api/v1/apps/{name}/bad-release", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleFindBadRelease))
}
