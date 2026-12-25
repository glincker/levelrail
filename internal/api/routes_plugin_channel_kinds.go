package api

import "net/http"

func (rt *Router) registerPluginChannelKindRoutes(mux *http.ServeMux) {
	// ref: f4f3e2a9b441
	// Channel forms need plugin names without the root-only plugin list.
	mux.HandleFunc("GET /api/v1/plugin-channel-kinds", rt.requireAbility(AbilityRead, rt.handleListPluginChannelKinds))
}
