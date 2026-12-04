package api

import "net/http"

func (rt *Router) registerCIRepoRoutes(mux *http.ServeMux) {
	// ref: f914f63faee3
	mux.HandleFunc("GET /api/v1/ci/repos", rt.requireAbility(AbilityRead, rt.handleListCIRepos))
	mux.HandleFunc("POST /api/v1/ci/repos", rt.requireAbility(AbilityWrite, rt.handleCreateCIRepo))
	mux.HandleFunc("DELETE /api/v1/ci/repos/{name}", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleDeleteCIRepo))
	mux.HandleFunc("POST /api/v1/ci/repos/{name}/convert", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleConvertCIRepo))
}
