package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// refuseForeignBackup writes a 409 and returns true when a backup row was taken
// by an earlier database that used the same name. Rows from before instance ids
// existed are trusted only if the database is not newer than the backup.
func refuseForeignBackup(w http.ResponseWriter, db *store.DesiredDatabase, backupID, instanceID, startedAt string) bool {
	if db.OwnsBackup(instanceID, startedAt) {
		return false
	}
	writeError(w, http.StatusConflict, fmt.Sprintf("backup %q belongs to an earlier database that used the name %q and cannot be used with this one", backupID, db.Name))
	return true
}

// authorizeBackupSource requires the backup to be name's own. A caller who
// cannot read the database it was taken from is told it does not exist.
func (rt *Router) authorizeBackupSource(w http.ResponseWriter, r *http.Request, h store.BackupHistory, name string) bool {
	if h.DatabaseName == name {
		return true
	}
	if rt.authorizeRunRef(w, r, AbilityRead, "backup not found", drillBackupRef(h)) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("backup %q was taken from database %q, not %q", h.ID, h.DatabaseName, name))
	}
	return false
}

// refuseForeignBaseBackup is refuseForeignBackup for a base backup named by id.
// A backup of another database is answered like a missing one.
func (rt *Router) refuseForeignBaseBackup(w http.ResponseWriter, r *http.Request, db *store.DesiredDatabase, baseID string) bool {
	if rt.baseBackupHistory == nil {
		return false
	}
	rows, err := rt.baseBackupHistory.ListBaseBackupHistory(r.Context(), db.Name)
	if err != nil {
		rt.internalError(w, "api: check base backup owner failed", err, slog.String("name", db.Name))
		return true
	}
	for _, b := range rows {
		if b.ID == baseID {
			return refuseForeignBackup(w, db, b.ID, b.InstanceID, b.StartedAt)
		}
	}
	// The store hides an earlier database's rows from the list, so look the id up directly.
	getter, ok := rt.baseBackupHistory.(interface {
		GetBaseBackupHistory(ctx context.Context, id string) (store.BaseBackupHistory, error)
	})
	if !ok {
		return false
	}
	b, err := getter.GetBaseBackupHistory(r.Context(), baseID)
	if err != nil && !errors.Is(err, store.ErrBaseBackupHistoryNotFound) {
		rt.internalError(w, "api: check base backup owner failed", err, slog.String("name", db.Name))
		return true
	}
	if err != nil || b.DatabaseName != db.Name {
		writeError(w, http.StatusNotFound, "backup not found")
		return true
	}
	return refuseForeignBackup(w, db, b.ID, b.InstanceID, b.StartedAt)
}

// refuseTargetBeforeBackup writes a 409 when target predates the end of the chosen base backup, which recovery cannot reach.
func (rt *Router) refuseTargetBeforeBackup(w http.ResponseWriter, r *http.Request, db *store.DesiredDatabase, baseID string, target time.Time) bool {
	if rt.baseBackupHistory == nil {
		return false
	}
	rows, err := rt.baseBackupHistory.ListBaseBackupHistory(r.Context(), db.Name)
	if err != nil {
		rt.internalError(w, "api: check base backup time failed", err, slog.String("name", db.Name))
		return true
	}
	for _, b := range rows {
		done, perr := time.Parse(time.RFC3339, b.FinishedAt)
		if b.ID == baseID && perr == nil && target.Before(done) {
			writeError(w, http.StatusConflict, fmt.Sprintf("target_time is before base backup %q finished at %s: pick a later time or an older base backup", baseID, b.FinishedAt))
			return true
		}
	}
	return false
}
