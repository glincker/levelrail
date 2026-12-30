package api

import "net/http"

func (rt *Router) registerAppEgressReportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/egress-report", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppEgressReport))
	mux.HandleFunc("GET /api/v1/apps/{name}/egress-log", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppEgressLog))
	// Egress allowlist proposal from the app's saved outbound traffic, once enough history is saved.
	mux.HandleFunc("GET /api/v1/apps/{name}/egress-proposal", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleAppEgressProposal))
}
