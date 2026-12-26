package api

import "net/http"

func (rt *Router) registerMePreferencesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/preferences/appearance", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetMePreferenceAppearance))
	mux.HandleFunc("PUT /api/v1/me/preferences/appearance", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handlePutMePreferenceAppearance))
	mux.HandleFunc("DELETE /api/v1/me/preferences/appearance", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleDeleteMePreferenceAppearance))

	mux.HandleFunc("GET /api/v1/me/preferences/ui-mode", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetMeUIMode))
	mux.HandleFunc("PUT /api/v1/me/preferences/ui-mode", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handlePutMeUIMode))
	mux.HandleFunc("DELETE /api/v1/me/preferences/ui-mode", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleDeleteMeUIMode))

	mux.HandleFunc("GET /api/v1/me/preferences/layout", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetMeLayout))
	mux.HandleFunc("PUT /api/v1/me/preferences/layout", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handlePutMeLayout))
	mux.HandleFunc("DELETE /api/v1/me/preferences/layout", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleDeleteMeLayout))

	mux.HandleFunc("GET /api/v1/me/preferences/view-mode", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetMeViewMode))
	mux.HandleFunc("PUT /api/v1/me/preferences/view-mode", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handlePutMeViewMode))
	mux.HandleFunc("DELETE /api/v1/me/preferences/view-mode", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleDeleteMeViewMode))

	mux.HandleFunc("GET /api/v1/me/preferences/template-favorites", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetMeTemplateFavorites))
	mux.HandleFunc("PUT /api/v1/me/preferences/template-favorites", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handlePutMeTemplateFavorites))

	mux.HandleFunc("GET /api/v1/me/preferences/push", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetMePushPreferences))
	mux.HandleFunc("PUT /api/v1/me/preferences/push", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handlePutMePushPreferences))
}
