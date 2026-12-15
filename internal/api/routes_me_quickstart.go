package api

import "net/http"

func (rt *Router) registerMeQuickstartRoutes(mux *http.ServeMux) {
	// ref: 09b1e9bce7f0
	mux.HandleFunc("GET /api/v1/me/quickstart", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleGetMeQuickstart))
	mux.HandleFunc("POST /api/v1/me/quickstart/skip", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleSkipMeQuickstart))
	mux.HandleFunc("POST /api/v1/me/quickstart/unskip", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleUnskipMeQuickstart))
	mux.HandleFunc("POST /api/v1/me/quickstart/dismiss", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleDismissMeQuickstart))
	mux.HandleFunc("POST /api/v1/me/quickstart/reset", rt.requireAbilityDecided(AbilityRead, allowAnyAuthenticated, rt.handleResetMeQuickstart))
}
