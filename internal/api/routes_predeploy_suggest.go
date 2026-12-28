package api

import "net/http"

func (rt *Router) registerPredeploySuggestRoutes(mux *http.ServeMux) {
	// ref: 0a2213a7ff44
	// The migration command the connected repository calls for.
	mux.HandleFunc("GET /api/v1/apps/{name}/predeploy-suggestion", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPredeploySuggestion))
	// Set that command as the pre-deploy hook. Nothing is deployed.
	mux.HandleFunc("POST /api/v1/apps/{name}/predeploy-suggestion", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleApplyPredeploySuggestion))
}
