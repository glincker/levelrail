package api

import "net/http"

func (rt *Router) registerAddonsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/addons", rt.requireAbility(AbilityRead, rt.handleListAddons))
	mux.HandleFunc("GET /api/v1/addons/lang/{locale}/{ns}", rt.requireAbility(AbilityRead, rt.handleAddonLangFile))
}
