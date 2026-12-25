package api

import "net/http"

func (rt *Router) registerEnvironmentSettingsDiffRoutes(mux *http.ServeMux) {
	// ref: 50e93c2e0881
	// Compares app settings between two environments of one project, filtered to the apps the caller can read.
	mux.HandleFunc("GET /api/v1/projects/{id}/environments/settings-diff", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleEnvironmentSettingsDiff)))
}
