package api

import "net/http"

func (rt *Router) registerAppStopRoutes(mux *http.ServeMux) {
	// ref: c02194bb0ec7
	mux.HandleFunc("GET /api/v1/apps/{name}/stops", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppStops))
	// Changes a runtime option like the runtime PUT does, so it needs the same ability.
	mux.HandleFunc("POST /api/v1/apps/{name}/stops/fix", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleFixAppStops))
	mux.HandleFunc("GET /api/v1/stops", rt.requireAbility(AbilityRead, rt.handleListStops))
}
