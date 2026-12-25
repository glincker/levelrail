package api

import "net/http"

// registerScheduleOverviewRoutes wires the timeline of upcoming scheduled work and spreading crowded start times.
func (rt *Router) registerScheduleOverviewRoutes(mux *http.ServeMux) *scheduleSpread {
	// ref: 1ccd5d4bfc5f
	mux.HandleFunc("GET /api/v1/schedules", rt.requireAbility(AbilityRead, rt.handleScheduleOverview))
	sp := newScheduleSpread(rt)
	mux.HandleFunc("GET /api/v1/schedules/pressure", rt.requireAbility(AbilityRead, sp.handlePressure))
	mux.HandleFunc("POST /api/v1/schedules/spread/plan", rt.requireAbility(AbilityDeploy, sp.handlePlan))
	// Each row is checked again by its schedule's own route, with that route's ability.
	mux.HandleFunc("POST /api/v1/schedules/spread/apply", rt.requireAbility(AbilityDeploy, sp.handleApply))
	return sp
}
