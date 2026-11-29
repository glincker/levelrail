package api

import "net/http"

func (rt *Router) registerAddonsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/addons", rt.requireAbility(AbilityRead, rt.handleListAddons))
	mux.HandleFunc("GET /api/v1/addons/lang/{locale}/{ns}", rt.requireAbility(AbilityRead, rt.handleAddonLangFile))
	mux.HandleFunc("GET /api/v1/addons/index", rt.requireAbility(AbilityRead, rt.handleAddonsIndex))
	mux.HandleFunc("POST /api/v1/addons/refresh", rt.requireAbility(AbilityRoot, rt.handleAddonsRefresh))
	mux.HandleFunc("POST /api/v1/addons/install", rt.requireAbility(AbilityRoot, rt.handleAddonsInstall))
	mux.HandleFunc("POST /api/v1/addons/install-file", rt.requireAbility(AbilityRoot, rt.handleAddonsInstallFile))
	mux.HandleFunc("POST /api/v1/addons/{id}/rollback", rt.requireAbility(AbilityRoot, rt.handleAddonsRollback))
	mux.HandleFunc("DELETE /api/v1/addons/{id}", rt.requireAbility(AbilityRoot, rt.handleAddonsRemove))
}
