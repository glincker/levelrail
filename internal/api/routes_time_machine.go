package api

import "net/http"

// registerTimeMachineRoutes: recorded states of the whole server. Root only,
// every point holds the definition of every resource.
func (rt *Router) registerTimeMachineRoutes(mux *http.ServeMux) {
	// ref: 0aaf0b91f61e
	// Recorded points, newest first. ?before= pages by id, ?at= returns the point in force at that time.
	mux.HandleFunc("GET /api/v1/time-machine", rt.requireAbility(AbilityRoot, rt.handleTimeMachineList))
	// Record the current state now, pinned.
	mux.HandleFunc("POST /api/v1/time-machine", rt.requireAbility(AbilityRoot, rt.handleTimeMachineSave))
	// One point with its documents. Env values are never recorded.
	mux.HandleFunc("GET /api/v1/time-machine/{id}", rt.requireAbility(AbilityRoot, rt.handleTimeMachineGet))
	// Change the label or the pin of a point.
	mux.HandleFunc("PATCH /api/v1/time-machine/{id}", rt.requireAbility(AbilityRoot, rt.handleTimeMachinePatch))
	// Compare a point with now or with another point (?to=).
	mux.HandleFunc("GET /api/v1/time-machine/{id}/diff", rt.requireAbility(AbilityRoot, rt.handleTimeMachineDiff))
	// Plan putting resources back the way a point recorded them.
	mux.HandleFunc("POST /api/v1/time-machine/{id}/plan", rt.requireAbility(AbilityRoot, rt.handleTimeMachinePlan))
	// Apply that plan. Needs expected_plan_hash, never deletes.
	mux.HandleFunc("POST /api/v1/time-machine/{id}/restore", rt.requireAbility(AbilityRoot, rt.handleTimeMachineRestore))
}
