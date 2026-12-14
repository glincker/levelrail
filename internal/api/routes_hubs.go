package api

import "net/http"

func (rt *Router) registerProviderHubRoutes(mux *http.ServeMux) {
	// ref: 8b973baf7dd7
	// Lists every provider hub with its stored connection state and enabled features, without calling the provider.
	mux.HandleFunc("GET /api/v1/hubs", rt.requireAbility(AbilityRoot, rt.handleListHubs))
}
