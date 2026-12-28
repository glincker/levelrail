package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/dbauthz"
)

func (rt *Router) registerIndexFixRoutes(mux *http.ServeMux) {
	// ref: dd8f7585a833
	mux.HandleFunc("GET /api/v1/databases/{name}/index-fixes", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleListIndexFixes))
	mux.HandleFunc("POST /api/v1/databases/{name}/index-fixes", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleStartIndexFix))
	mux.HandleFunc("POST /api/v1/databases/{name}/index-fixes/{id}/undo", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handleUndoIndexFix))
}
