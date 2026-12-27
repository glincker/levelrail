package api

import "net/http"

// registerAutoHostRoutes registers the per-app automatic hostname opt-out and the certificate budget meter.
func (rt *Router) registerAutoHostRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/apps/{name}/protection", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppProtection))
	mux.HandleFunc("PUT /api/v1/apps/{name}/protection", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handlePutAppProtection))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/protection", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleDeleteAppProtection))
	mux.HandleFunc("GET /api/v1/apps/{name}/expiry", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppExpiry))
	mux.HandleFunc("PUT /api/v1/apps/{name}/expiry", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppExpiry))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/expiry", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleClearAppExpiry))
	// Host port map and apps missing limits, probes or a pinned image tag.
	mux.HandleFunc("GET /api/v1/fleet-audit", rt.requireAbility(AbilityRead, rt.handleGetFleetAudit))
	// Suggested memory limits for apps without one, and the per app write that sets them.
	mux.HandleFunc("GET /api/v1/fleet-audit/memory-plan", rt.requireAbility(AbilityRead, rt.handleGetFleetMemoryPlan))
	mux.HandleFunc("POST /api/v1/fleet-audit/memory-limits", rt.requireAbility(AbilityWrite, rt.handleSetFleetMemoryLimits))
	// Alerts, deploys, app events and node changes for one app in a time window, oldest first.
	mux.HandleFunc("GET /api/v1/apps/{name}/incident-timeline", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetIncidentTimeline))
	// The install wide boot order as ordered stages.
	mux.HandleFunc("GET /api/v1/start-order", rt.requireAbility(AbilityRoot, rt.handleGetStartOrder))
	mux.HandleFunc("GET /api/v1/apps/{name}/start-after", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppStartAfter))
	mux.HandleFunc("GET /api/v1/apps/{name}/helpers", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleGetAppHelpersConfig))
	mux.HandleFunc("PUT /api/v1/apps/{name}/helpers", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppHelpers))
	mux.HandleFunc("GET /api/v1/apps/{name}/devices", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleListAppDevices))
	mux.HandleFunc("PUT /api/v1/apps/{name}/devices", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleGrantAppDevice))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/devices", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleRevokeAppDevice))
	mux.HandleFunc("PUT /api/v1/apps/{name}/start-after", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppStartAfter))
	mux.HandleFunc("GET /api/v1/apps/{name}/identity", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppWorkloadIdentity))
	mux.HandleFunc("PUT /api/v1/apps/{name}/identity", rt.requireAbilityForResource(AbilityWrite, appResourceFromPath, rt.handleSetAppWorkloadIdentity))
	mux.HandleFunc("GET /api/v1/apps/{name}/restart-schedule", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppRestartSchedule))
	mux.HandleFunc("PUT /api/v1/apps/{name}/restart-schedule", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleSetAppRestartSchedule))
	mux.HandleFunc("DELETE /api/v1/apps/{name}/restart-schedule", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleClearAppRestartSchedule))
	mux.HandleFunc("GET /api/v1/apps/{name}/auto-host", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppAutoHost))
	mux.HandleFunc("PUT /api/v1/apps/{name}/auto-host", rt.requireAbilityForResource(AbilityWriteSensitive, appResourceFromPath, rt.handleSetAppAutoHost))
	mux.HandleFunc("GET /api/v1/certificates/budget", rt.requireAbility(AbilityRead, rt.handleGetCertBudget))
	mux.HandleFunc("GET /api/v1/doctor/reachability", rt.requireAbility(AbilityRead, rt.handleDoctorReachability))
	mux.HandleFunc("GET /api/v1/doctor/host-readiness", rt.requireAbility(AbilityRoot, rt.handleDoctorHostReadiness))
}
