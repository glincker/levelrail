package api

import "net/http"

func (rt *Router) registerPluginConfigRoutes(mux *http.ServeMux) {
	// ref: e260e8eb1bff
	// Settings can add an outbound host to third-party code, so both routes are AbilityRoot.
	mux.HandleFunc("GET /api/v1/plugin-config/{name}", rt.requireAbility(AbilityRoot, rt.handleGetPluginConfig))
	mux.HandleFunc("PUT /api/v1/plugin-config/{name}", rt.requireAbility(AbilityRoot, rt.handleSetPluginConfig))
}
