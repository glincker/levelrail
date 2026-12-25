package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/dbauthz"
)

// registerDatabaseCollationRoutes mounts the check and rebuild of indexes whose sorting rules changed.
func (rt *Router) registerDatabaseCollationRoutes(mux *http.ServeMux) {
	// ref: 0589d9522bf1
	mux.HandleFunc("GET /api/v1/databases/{name}/collation", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleGetDatabaseCollation))
	mux.HandleFunc("GET /api/v1/databases/{name}/collation/run", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleGetDatabaseCollationRun))
	mux.HandleFunc("POST /api/v1/databases/{name}/collation/rebuild", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleRebuildDatabaseCollation))
	mux.HandleFunc("POST /api/v1/databases/{name}/collation/stop", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleStopDatabaseCollation))
}
