package api

import "net/http"

func (rt *Router) registerAppFollowRoutes(mux *http.ServeMux) {
	// ref: e7b048cf9c11
	mux.HandleFunc("GET /api/v1/apps/{name}/follow", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppFollow))
	mux.HandleFunc("PUT /api/v1/apps/{name}/follow", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handlePutAppFollow))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/follow", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleDeleteAppFollow))
	mux.HandleFunc("GET /api/v1/me/follows", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleListMyFollows))
}
