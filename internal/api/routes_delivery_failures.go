package api

import "net/http"

func (rt *Router) registerDeliveryFailureRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/delivery-failures", rt.requireAbility(AbilityRead, rt.handleDeliveryFailures))
	mux.HandleFunc("GET /api/v1/apps/{name}/delivery-failures", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppDeliveryFailures))
}
