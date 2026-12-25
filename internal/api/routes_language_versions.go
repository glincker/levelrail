package api

import "net/http"

func (rt *Router) registerLanguageVersionRoutes(mux *http.ServeMux) {
	// ref: 78d9408989aa
	// Language and base system versions of one app, with the change that moves an old one.
	mux.HandleFunc("GET /api/v1/apps/{name}/language-version", rt.requireAbilityForResource(AbilityReadSensitive, appResourceFromPath, rt.handleGetLanguageVersion))
	// Open a pull request with the reviewed version change. Never merges or deploys.
	mux.HandleFunc("POST /api/v1/apps/{name}/language-version/pull-request", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleLanguageVersionPR))
	// The versions of every app the caller can read.
	mux.HandleFunc("GET /api/v1/updates/language-versions", rt.requireAbility(AbilityRead, rt.handleListLanguageVersions))
}
