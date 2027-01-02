package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

// PostgresPITRCloneRunner is the optional PITRRestoreRunner capability that
// restores into a new database; *backup.PITRRunner satisfies it.
type PostgresPITRCloneRunner interface {
	RunPITRCloneRestore(ctx context.Context, historyID, sourceName, newName, baseBackupHistoryID, sourceContainer, newContainer string, target time.Time) error
}

// handlePostgresPITRClone creates req.RestoreAs, held suspended until its data
// volume is filled, and restores db into it. db itself is only read.
func (rt *Router) handlePostgresPITRClone(w http.ResponseWriter, r *http.Request, db *store.DesiredDatabase, req triggerPITRRestoreRequest, target time.Time) {
	// ref: f678d9495c40
	runner, ok := rt.pitrRestoreRunner.(PostgresPITRCloneRunner)
	if !ok {
		writeError(w, http.StatusNotImplemented, "restoring into a new database is not configured on this control plane")
		return
	}
	name := db.Name
	if !validDatabaseName(req.RestoreAs) {
		writeError(w, http.StatusBadRequest, "restore_as must be 1-63 characters: lowercase letters, digits and hyphens, starting with a letter")
		return
	}
	if req.RestoreAs == name {
		writeError(w, http.StatusBadRequest, "restore_as must differ from the source database's own name")
		return
	}
	if !rt.isLocalNode(db.NodeID) {
		writeError(w, http.StatusConflict, "restoring into a new database is only supported for databases on the control plane's own node")
		return
	}

	sourceContainer := databaseContainerName(name)
	if err := rt.pitrRestoreRunner.ValidateTarget(r.Context(), name, sourceContainer, target); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	env, err := rt.environments.EnvironmentOfDatabase(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: trigger pitr restore: resolve source environment failed", err, slog.String("name", name))
		return
	}
	historyID, err := randomPITRRestoreHistoryID()
	if err != nil {
		rt.internalError(w, "api: trigger pitr restore: generate id failed", err)
		return
	}

	// Claimed before the row exists, so there is no window to start the empty database.
	release, ok := backup.ClaimCloneFill(req.RestoreAs)
	if !ok {
		writeError(w, http.StatusConflict, "a restore into this database name is already running")
		return
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()

	defer lockAppName(req.RestoreAs)()
	if !rt.createDesiredDatabase(w, r, databaseResource{
		Name: req.RestoreAs, Engine: db.Engine, Version: db.Version, ProjectID: db.ProjectID,
		NodeID: db.NodeID, Resources: db.Resources, startSuspended: true,
	}) {
		return
	}
	// The copy holds the source's data, so it keeps the source's environment and its protections.
	if env != nil {
		if err := rt.setDatabaseEnvironment(r.Context(), req.RestoreAs, env.ID); err != nil {
			// Nothing was restored yet, so drop the empty row instead of leaving it unprotected.
			if derr := rt.databases.DeleteDesiredDatabase(context.WithoutCancel(r.Context()), req.RestoreAs); derr != nil {
				rt.logger.Error("api: trigger pitr restore: delete empty database failed", slog.String("error", derr.Error()), slog.String("name", req.RestoreAs))
			}
			rt.internalError(w, "api: trigger pitr restore: copy environment failed", err, slog.String("name", req.RestoreAs))
			return
		}
	}
	rt.copyDatabaseTLSMode(r.Context(), name, req.RestoreAs)

	newContainer := databaseContainerName(req.RestoreAs)
	started = true
	go func() { //nolint:gosec // deliberately not r.Context(): it is cancelled when this handler returns, which would abort the restore at once
		defer release()
		defer safego.RecoverThen("postgres pitr clone restore", func() { rt.failPITRRestoreRun(name, historyID) })
		if err := runner.RunPITRCloneRestore(context.Background(), historyID, name, req.RestoreAs, req.BaseBackupID, sourceContainer, newContainer, target); err != nil {
			rt.logger.Error("api: pitr restore run failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("database", name), slog.String("new_database", req.RestoreAs))
		}
	}()

	writeJSON(w, http.StatusAccepted, pitrRestoreHistoryResource{
		ID:                  historyID,
		DatabaseName:        name,
		BaseBackupHistoryID: req.BaseBackupID,
		TargetTimestamp:     target.UTC().Format(time.RFC3339),
		Status:              store.BackupStatusRunning,
	})
}
