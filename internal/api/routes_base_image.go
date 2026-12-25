package api

import "net/http"

func (rt *Router) registerBaseImageRoutes(mux *http.ServeMux) {
	// ref: 89331f62cfd8
	// Base images of the running build and whether their tags moved.
	mux.HandleFunc("GET /api/v1/apps/{name}/base-image", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetBaseImage))
	// Ask the registry for the current base image digests now.
	mux.HandleFunc("POST /api/v1/apps/{name}/base-image/check", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleCheckBaseImage))
	// Queue a no-cache rebuild of the running commit on the current base images.
	mux.HandleFunc("POST /api/v1/apps/{name}/base-image/rebuild", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleRebuildBaseImage))
	// Whether the app is rebuilt on its own when a base image gets a security fix, and the last such rebuild.
	mux.HandleFunc("GET /api/v1/apps/{name}/base-image/auto-rebuild", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetBaseImageAutoRebuild))
	// Turn automatic security rebuilds on or off, and set the app's update window.
	mux.HandleFunc("PUT /api/v1/apps/{name}/base-image/auto-rebuild", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleSetBaseImageAutoRebuild))
}
