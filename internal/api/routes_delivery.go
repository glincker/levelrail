package api

import "net/http"

func (rt *Router) registerDeliveryRoutes(mux *http.ServeMux) {
	// ref: 587a7acb0a63
	mux.HandleFunc("GET /api/v1/delivery-metrics", rt.requireAbility(AbilityRead, rt.handleDeliveryMetrics))
	mux.HandleFunc("GET /api/v1/apps/{name}/delivery-metrics", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppDeliveryMetrics))
}
