package api

import (
	"context"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbschema"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type schemaCompareResponse struct {
	// Database is the one the SQL is written for; With is the one it would then match.
	Database string `json:"database"`
	With     string `json:"with"`
	dbschema.Result
}

// handleCompareDatabaseSchemas handles GET /api/v1/databases/{name}/schema-compare?with=other.
// "added" means the other database has the object and {name} does not.
func (rt *Router) handleCompareDatabaseSchemas(w http.ResponseWriter, r *http.Request) {
	name, with := r.PathValue("name"), r.URL.Query().Get("with")
	if with == "" {
		writeError(w, http.StatusBadRequest, "with is required: the database to compare with")
		return
	}
	if with == name {
		writeError(w, http.StatusBadRequest, "with must be a different database")
		return
	}
	noteSecondDatabase(r, with)
	// A database the caller may not read gives the same answer as a missing one, before any other state shows.
	if allowed, hidden := rt.dbActionVerdict(r, dbauthz.ActionRead, with); hidden || !allowed || !rt.agentMayReadDatabase(r, with) {
		noteDenied(r)
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	// The route gate checks only {name}; an unfinished copy may still hold unmasked values.
	if !rt.requireReachableBranch(w, r, with) {
		return
	}
	timeout := time.Duration(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyDatabasesSchemaDiffTimeoutSeconds)) * time.Second
	maxObjects := rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyDatabasesSchemaDiffMaxObjects)
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()

	// The other database is resolved first, so a missing one answers 404 whatever state {name} is in.
	headTarget, ok := rt.schemaTarget(ctx, w, r, with, timeout)
	if !ok {
		return
	}
	baseTarget, ok := rt.schemaTarget(ctx, w, r, name, timeout)
	if !ok {
		return
	}
	head, ok := rt.readSchemaFrom(ctx, w, headTarget, with, maxObjects)
	if !ok {
		return
	}
	base, ok := rt.readSchemaFrom(ctx, w, baseTarget, name, maxObjects)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, schemaCompareResponse{Database: name, With: with, Result: dbschema.Diff(base, head)})
}
