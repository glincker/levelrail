package api

import "net/http"

func (rt *Router) registerPluginUsesRoutes(mux *http.ServeMux) {
	// ref: a4914c4815b9
	// What stops working if this plugin is disabled or removed. Read only.
	mux.HandleFunc("GET /api/v1/plugin-uses/{name}", rt.requireAbility(AbilityRoot, rt.handlePluginUses))
}
