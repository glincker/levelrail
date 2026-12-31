package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/dbauthz"
)

// registerDatabaseInsightRoutes mounts the read-only schema export, restore estimate, backup days and report routes.
func (rt *Router) registerDatabaseInsightRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/databases/{name}/schema/export", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleExportDatabaseSchema))
	mux.HandleFunc("GET /api/v1/databases/{name}/restore-estimate", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleDatabaseRestoreEstimate))
	mux.HandleFunc("GET /api/v1/databases/{name}/backup-days", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleDatabaseBackupDays))
	mux.HandleFunc("GET /api/v1/databases/{name}/report", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleDatabaseReport))
}
