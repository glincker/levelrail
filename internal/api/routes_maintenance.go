package api

import "net/http"

// registerScheduledMaintenanceRoutes wires scheduled maintenance windows and the
// read-only change calendar.
func (rt *Router) registerScheduledMaintenanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/scheduled-maintenance", rt.requireAbility(AbilityRead, rt.handleListScheduledMaintenance))
	mux.HandleFunc("POST /api/v1/scheduled-maintenance", rt.requireAbility(AbilityWriteSensitive, rt.idempotent(rt.handleCreateScheduledMaintenance)))
	// Lists the alert kinds a window would mute, the ones that still fire, the apps it covers and what is scheduled inside it. Changes nothing.
	mux.HandleFunc("POST /api/v1/scheduled-maintenance/plan", rt.requireAbility(AbilityRead, rt.handlePlanScheduledMaintenance))
	// Changes the title, message or end of a window that is not over. A deploy freeze and an alert silence follow the new end.
	mux.HandleFunc("PATCH /api/v1/scheduled-maintenance/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleChangeScheduledMaintenance))
	// Ends a running window now and keeps it in the status page history. Alerts that are still true notify again.
	mux.HandleFunc("POST /api/v1/scheduled-maintenance/{id}/end", rt.requireAbility(AbilityWriteSensitive, rt.handleEndScheduledMaintenance))
	mux.HandleFunc("GET /api/v1/maintenance/domains", rt.requireAbility(AbilityRead, rt.handleListFleetMaintenance))
	mux.HandleFunc("POST /api/v1/maintenance/preview", rt.requireAbility(AbilityRead, rt.handlePreviewMaintenance))
	mux.HandleFunc("DELETE /api/v1/scheduled-maintenance/{id}", rt.requireAbility(AbilityWriteSensitive, rt.handleDeleteScheduledMaintenance))
}
