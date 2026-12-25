package api

import "net/http"

func (rt *Router) registerOnCallCheckRoutes(mux *http.ServeMux) {
	// ref: 6a1ff4bf1db5
	// Says for every enabled schedule whether a page in the coming days would reach someone.
	mux.HandleFunc("GET /api/v1/oncall/check", rt.requireAbility(AbilityRead, rt.handleOnCallCheck))
	// Same check for one on-call schedule.
	mux.HandleFunc("GET /api/v1/oncall/schedules/{id}/check", rt.requireAbility(AbilityRead, rt.handleOnCallScheduleCheck))
}
