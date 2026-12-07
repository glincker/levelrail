package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbsleep"
	"github.com/glincker/levelrail/internal/store"
)

var errCloneFilling = errors.New("a restore is still filling this database, wait for it to finish")

// handleStopDatabase handles POST /api/v1/databases/{name}/stop: sets
// Suspended, the database counterpart to handleStopApp. No request
// body. The reconciler (not this handler) is what actually removes the
// container, on its next pass; see
// internal/reconcile/database's own Suspended handling in Reconcile.
// Unlike delete, this keeps the desired database row (and its data
// volume) exactly as they are.
func (rt *Router) handleStopDatabase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if err := rt.setDatabaseSuspended(r.Context(), name, true); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if errors.Is(err, errCloneFilling) {
		writeError(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		rt.logger.Error("api: stop database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	rt.reloadAndWriteDatabase(w, r, name, "stop database")
}

// setDatabaseSuspended is a manual stop or start, serialized with sleep and wake.
func (rt *Router) setDatabaseSuspended(ctx context.Context, name string, suspended bool) error {
	if backup.CloneFilling(name) {
		return errCloneFilling
	}
	defer dbsleep.Lock(name)()
	return rt.databases.UpdateDatabaseSuspended(ctx, name, suspended)
}

// handleStartDatabase starts a stopped database.
//
// handleStartDatabase handles POST /api/v1/databases/{name}/start:
// clears Suspended, letting the reconciler recreate the container on its
// next pass, against the same data volume it always used. No request
// body.
func (rt *Router) handleStartDatabase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if backup.CloneFilling(name) {
		writeError(w, http.StatusConflict, errCloneFilling.Error())
		return
	}
	unlock := dbsleep.Lock(name)
	wasSuspended := false
	if d, err := rt.databases.GetDesiredDatabase(r.Context(), name); err == nil {
		wasSuspended = d.Suspended
	}
	err := rt.databases.UpdateDatabaseSuspended(r.Context(), name, false)
	unlock()

	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.logger.Error("api: start database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Starting a stopped database recreates its container, so a staged set goes live with it.
	if wasSuspended {
		rt.applyStagedDatabaseParams(r, name)
	}

	rt.reloadAndWriteDatabase(w, r, name, "start database")
}
