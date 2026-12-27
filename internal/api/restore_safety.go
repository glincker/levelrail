package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/store"
)

const (
	safetyBackupLabel          = "Before restore"
	msgSafetyBackupNeedsTarget = "no backup storage is saved for this database, save a backup schedule or take a backup first, or restore without the safety backup"
)

// prepareSafetyBackup refuses up front what would make the pre-restore backup fail, and returns the step that takes it.
func (rt *Router) prepareSafetyBackup(w http.ResponseWriter, r *http.Request, db *store.DesiredDatabase) (step func(context.Context) error, release func(), ok bool) {
	// ref: 006b94a2b673
	if rt.backupRunner == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return nil, nil, false
	}
	if db.BackupTargetID == "" {
		writeError(w, http.StatusBadRequest, msgSafetyBackupNeedsTarget)
		return nil, nil, false
	}
	if rt.refuseLowDisk(w, diskguard.OpBackup) {
		return nil, nil, false
	}
	release, ok = rt.claimDatabaseBackup(w, r, db)
	if !ok {
		return nil, nil, false
	}
	historyID, ok := rt.prepareBackupTrigger(w, r, db.BackupTargetID, "api: trigger restore: safety backup", db.BackupTargetID)
	if !ok {
		release()
		return nil, nil, false
	}
	if ls, isLS := rt.backupHistory.(backupLabelStore); isLS {
		if err := ls.SetBackupLabel(r.Context(), historyID, safetyBackupLabel); err != nil {
			rt.logger.Warn("api: trigger restore: label safety backup failed", slog.String("error", err.Error()), slog.String("id", historyID))
		}
	}
	name, engine, targetID := db.Name, db.Engine, db.BackupTargetID
	step = func(ctx context.Context) error {
		return rt.backupRunner.RunBackup(ctx, historyID, name, engine, databaseContainerName(name), targetID)
	}
	return step, release, true
}
