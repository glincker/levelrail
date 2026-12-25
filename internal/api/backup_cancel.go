package api

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// RunCanceler stops runs of this process; *backup.RunCancels satisfies it.
type RunCanceler interface {
	Cancel(kind store.RunKind, id, by string) error
}

type cancelRunResponse struct {
	ID string `json:"id"`
	// Status is canceling: the run still puts the app back before its row reads canceled.
	Status string `json:"status"`
}

const (
	msgBackupNotFound  = "backup not found"
	msgDrillNotFound   = "drill not found"
	msgRestoreNotFound = "restore not found"
)

// handleCancelBackup handles POST /api/v1/backups/runs/{id}/cancel.
func (rt *Router) handleCancelBackup(w http.ResponseWriter, r *http.Request) {
	// ref: 462f8c7334f2
	if !rt.runCancelReady(w) {
		return
	}
	h, err := rt.backupHistory.GetBackupHistory(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		writeError(w, http.StatusNotFound, msgBackupNotFound)
		return
	}
	if err != nil {
		rt.internalError(w, "api: cancel backup: load backup failed", err)
		return
	}
	if rt.authorizeCancelBackup(w, r, h, msgBackupNotFound) {
		rt.cancelRun(w, r, store.RunKindBackup, h.ID)
	}
}

// handleCancelBackupDrill handles POST /api/v1/backups/drills/{id}/cancel.
func (rt *Router) handleCancelBackupDrill(w http.ResponseWriter, r *http.Request) {
	if !rt.runCancelReady(w) {
		return
	}
	if rt.backupProtectionStore == nil {
		writeError(w, http.StatusNotImplemented, "restore drills are not configured on this control plane")
		return
	}
	d, err := rt.backupProtectionStore.GetBackupDrill(r.Context(), r.PathValue("id"))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, msgDrillNotFound)
		return
	}
	if err != nil {
		rt.internalError(w, "api: cancel drill: load drill failed", err)
		return
	}
	// Judged on the drilled backup, the same rule that decides who may start a drill of it.
	h, err := rt.backupHistory.GetBackupHistory(r.Context(), d.BackupHistoryID)
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		writeError(w, http.StatusNotFound, msgDrillNotFound)
		return
	}
	if err != nil {
		rt.internalError(w, "api: cancel drill: load backup failed", err)
		return
	}
	if rt.authorizeCancelBackup(w, r, h, msgDrillNotFound) {
		rt.cancelRun(w, r, store.RunKindDrill, d.ID)
	}
}

// handleCancelRestore handles POST /api/v1/backups/restores/{id}/cancel. AbilityRoot, like starting one.
func (rt *Router) handleCancelRestore(w http.ResponseWriter, r *http.Request) {
	if !rt.runCancelReady(w) {
		return
	}
	h, err := rt.restoreHistory.GetRestoreHistory(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrRestoreHistoryNotFound) {
		writeError(w, http.StatusNotFound, msgRestoreNotFound)
		return
	}
	if err != nil {
		rt.internalError(w, "api: cancel restore: load restore failed", err)
		return
	}
	ref := databaseRef(h.DatabaseName)
	if h.ResourceKind == store.BackupResourceKindVolume {
		ref = appRef(h.ServiceName)
	}
	if rt.authorizeRunRef(w, r, AbilityRoot, msgRestoreNotFound, ref) {
		rt.cancelRun(w, r, store.RunKindRestore, h.ID)
	}
}

func (rt *Router) runCancelReady(w http.ResponseWriter) bool {
	if rt.runCancels == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return false
	}
	return true
}

// authorizeRunRef refuses a row that names no resource, which authorizeRefs alone would let through.
func (rt *Router) authorizeRunRef(w http.ResponseWriter, r *http.Request, ability, notFound string, ref resourceRef) bool {
	if ref.id == "" {
		writeError(w, http.StatusNotFound, notFound)
		return false
	}
	return rt.authorizeRefs(w, r, ability, notFoundAs(http.StatusNotFound, notFound), ref)
}

// authorizeCancelBackup answers notFound for a hidden resource, so an id reveals nothing. External
// apps belong to the instance and keep their own refusal.
func (rt *Router) authorizeCancelBackup(w http.ResponseWriter, r *http.Request, h store.BackupHistory, notFound string) bool {
	if backup.IsExternalOwner(h.ServiceName) {
		return rt.externalAppCaller(w, r)
	}
	if !rt.authorizeRunRef(w, r, AbilityWriteSensitive, notFound, drillBackupRef(h)) {
		return false
	}
	var owned bool
	if h.ResourceKind == store.BackupResourceKindVolume {
		owned = rt.ownsVolumeBackup(r, h.ServiceName, h)
	} else {
		db, err := rt.databases.GetDesiredDatabase(r.Context(), h.DatabaseName)
		if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
			rt.internalError(w, "api: cancel run: load database failed", err, slog.String("name", h.DatabaseName))
			return false
		}
		owned = err == nil && db.OwnsBackup(h.InstanceID, h.StartedAt)
	}
	if !owned {
		writeError(w, http.StatusNotFound, notFound)
	}
	return owned
}

func (rt *Router) cancelRun(w http.ResponseWriter, r *http.Request, kind store.RunKind, id string) {
	err := rt.runCancels.Cancel(kind, id, rt.eventActor(r))
	switch {
	case errors.Is(err, backup.ErrRunNotRunning), errors.Is(err, backup.ErrRestorePastSwap):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		rt.internalError(w, "api: cancel run failed", err, slog.String("kind", string(kind)), slog.String("id", id))
	default:
		writeJSON(w, http.StatusAccepted, cancelRunResponse{ID: id, Status: "canceling"})
	}
}
