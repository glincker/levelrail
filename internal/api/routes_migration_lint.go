package api

import "net/http"

// registerMigrationLintRoutes wires the SQL lint. It reads text only and runs nothing, so AbilityRead is enough.
func (rt *Router) registerMigrationLintRoutes(mux *http.ServeMux) {
	// ref: dcd073911f81
	mux.HandleFunc("POST /api/v1/database-migrations/lint", rt.requireAbility(AbilityRead, rt.handleLintMigration))
}
