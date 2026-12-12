package api

import "net/http"

// registerScheduleOverviewRoutes wires the read-only timeline of upcoming scheduled work.
func (rt *Router) registerScheduleOverviewRoutes(mux *http.ServeMux) {
	// ref: 1ccd5d4bfc5f
	mux.HandleFunc("GET /api/v1/schedules", rt.requireAbility(AbilityRead, rt.handleScheduleOverview))
}
