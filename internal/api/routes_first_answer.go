package api

import "net/http"

func (rt *Router) registerFirstAnswerRoutes(mux *http.ServeMux) {
	// ref: 6fc4fd48f914
	// When the latest release of an app first answered a request.
	mux.HandleFunc("GET /api/v1/apps/{name}/first-answer", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppFirstAnswer))
}
