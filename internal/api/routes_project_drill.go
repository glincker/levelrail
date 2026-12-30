package api

import "net/http"

// registerProjectDrillRoutes registers the recovery drill. Each item is checked again with its own ability before a start.
func (rt *Router) registerProjectDrillRoutes(mux *http.ServeMux) {
	// ref: 1d68d5d05eaf
	mux.HandleFunc("GET /api/v1/projects/{id}/drills/plan", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handlePlanProjectDrill)))
	mux.HandleFunc("GET /api/v1/projects/{id}/drills", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleListProjectDrills)))
	mux.HandleFunc("GET /api/v1/projects/{id}/drills/{drillId}", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProjectDrill)))
	mux.HandleFunc("POST /api/v1/projects/{id}/drills", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.handleStartProjectDrill)))
	mux.HandleFunc("POST /api/v1/projects/{id}/drills/{drillId}/cancel", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.handleCancelProjectDrill)))
	// The project's drill cadence, with the next due time when one is set.
	mux.HandleFunc("GET /api/v1/projects/{id}/drill-schedule", rt.requireAbility(AbilityRead, rt.requireProjectAccess(AbilityRead, rt.handleGetProjectDrillSchedule)))
	mux.HandleFunc("PUT /api/v1/projects/{id}/drill-schedule", rt.requireAbility(AbilityWriteSensitive, rt.requireProjectAccess(AbilityWriteSensitive, rt.handlePutProjectDrillSchedule)))
}
