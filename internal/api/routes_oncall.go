package api

import "net/http"

func (rt *Router) registerOnCallRoutes(mux *http.ServeMux) {
	// ref: 0f6c8f54dc91
	// Lists on-call schedules with their members, overrides and escalation steps.
	mux.HandleFunc("GET /api/v1/oncall/schedules", rt.requireAbility(AbilityRead, rt.handleListOnCallSchedules))
	// Creates an on-call rotation with its escalation steps.
	mux.HandleFunc("POST /api/v1/oncall/schedules", rt.requireAbility(AbilityWrite, rt.handleCreateOnCallSchedule))
	// Returns one on-call schedule.
	mux.HandleFunc("GET /api/v1/oncall/schedules/{id}", rt.requireAbility(AbilityRead, rt.handleGetOnCallSchedule))
	// Replaces an on-call schedule's rotation and escalation steps; overrides are kept.
	mux.HandleFunc("PUT /api/v1/oncall/schedules/{id}", rt.requireAbility(AbilityWrite, rt.handleUpdateOnCallSchedule))
	// Deletes an on-call schedule with its overrides.
	mux.HandleFunc("DELETE /api/v1/oncall/schedules/{id}", rt.requireAbility(AbilityWrite, rt.handleDeleteOnCallSchedule))
	// Answers who is on call right now for each enabled schedule.
	mux.HandleFunc("GET /api/v1/oncall/now", rt.requireAbility(AbilityRead, rt.handleOnCallNow))
	// Puts a person on call for a time range, ahead of the rotation.
	mux.HandleFunc("POST /api/v1/oncall/schedules/{id}/overrides", rt.requireAbility(AbilityWrite, rt.handleAddOnCallOverride))
	// Removes one on-call override.
	mux.HandleFunc("DELETE /api/v1/oncall/schedules/{id}/overrides/{override_id}", rt.requireAbility(AbilityWrite, rt.handleDeleteOnCallOverride))
	rt.registerHostFixRoutes(mux)
}
