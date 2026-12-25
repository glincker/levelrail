package api

import "net/http"

func (rt *Router) registerLogDrainResendRoutes(mux *http.ServeMux) {
	// ref: 38b4fc25f265
	mux.HandleFunc("GET /api/v1/apps/{name}/log-drain/missed", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetMissedLogs))
	mux.HandleFunc("GET /api/v1/apps/{name}/log-drain/resend", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetLogResend))
	mux.HandleFunc("POST /api/v1/apps/{name}/log-drain/resend", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleStartLogResend))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/log-drain/resend", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleStopLogResend))
}
