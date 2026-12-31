package api

import "net/http"

func (rt *Router) registerAppImageHistoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/image-history", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppImageHistory))
}
