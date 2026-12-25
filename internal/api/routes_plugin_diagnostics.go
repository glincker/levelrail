package api

import "net/http"

func (rt *Router) registerPluginDiagnosticsRoutes(mux *http.ServeMux) {
	// ref: fc90d0cd65f0
	// Last output of a failed plugin. It can hold what the plugin printed, so root only.
	mux.HandleFunc("GET /api/v1/plugin-diagnostics/{name}", rt.requireAbility(AbilityRoot, rt.handlePluginDiagnostics))
	// Plugins that stop if this key is removed. Read only.
	mux.HandleFunc("GET /api/v1/plugin-keys/{id}/uses", rt.requireAbility(AbilityRoot, rt.handlePluginKeyUses))
}
