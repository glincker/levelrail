package api

import "net/http"

func (rt *Router) registerDeployLogSearchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/deploy-log-search", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleDeployLogSearch))
}
