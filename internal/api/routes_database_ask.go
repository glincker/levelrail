package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/dbauthz"
)

func (rt *Router) registerDatabaseAskRoutes(mux *http.ServeMux) {
	// Whether this database can be asked questions in plain language, and what would be sent to the AI provider.
	mux.HandleFunc("GET /api/v1/databases/{name}/ask", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionRead, rt.handleGetDatabaseAsk))
	// Turns plain language questions on or off for one database.
	mux.HandleFunc("PUT /api/v1/databases/{name}/ask", rt.requireAbilityForDatabase(AbilityRoot, dbauthz.ActionWrite, rt.handlePutDatabaseAsk))
	// Writes one read-only SQL statement for a question. It never runs it.
	mux.HandleFunc("POST /api/v1/databases/{name}/ask", rt.requireAbilityForDatabase(AbilityReadSensitive, dbauthz.ActionQuery, rt.handleDatabaseAsk))
}
