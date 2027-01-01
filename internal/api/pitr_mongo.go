package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

// MongoPITRRestoreRunner restores MongoDB to a point in time into a new
// database; *backup.MongoPITRRunner satisfies it.
type MongoPITRRestoreRunner interface {
	Validate(ctx context.Context, req backup.MongoPITRRestore) error
	Run(ctx context.Context, req backup.MongoPITRRestore) error
}

// handleTriggerMongoPITRRestore creates req.RestoreAs, suspended until the
// runner fills it from a backup plus the captured oplog. db is only read.
func (rt *Router) handleTriggerMongoPITRRestore(w http.ResponseWriter, r *http.Request, db *store.DesiredDatabase) {
	// ref: d564775e423c
	runner := rt.mongoPITRRestoreRunner
	if runner == nil {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
		return
	}
	var req triggerPITRRestoreRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.BaseBackupID == "" {
		writeError(w, http.StatusBadRequest, "base_backup_id is required: the id of a succeeded backup of this database")
		return
	}
	if !validDatabaseName(req.RestoreAs) {
		writeError(w, http.StatusBadRequest, "restore_as is required (1-63 characters: lowercase letters, digits and hyphens, starting with a letter): mongodb restores into a new database")
		return
	}
	if req.RestoreAs == db.Name {
		writeError(w, http.StatusBadRequest, "restore_as must differ from the source database's own name")
		return
	}
	target, err := time.Parse(time.RFC3339, req.TargetTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "target_time must be an RFC3339 timestamp")
		return
	}
	if !rt.isLocalNode(db.NodeID) {
		writeError(w, http.StatusConflict, "point-in-time restore is only supported for databases on the control plane's own node")
		return
	}
	historyID, err := randomPITRRestoreHistoryID()
	if err != nil {
		rt.internalError(w, "api: trigger pitr restore: generate id failed", err)
		return
	}
	run := backup.MongoPITRRestore{
		HistoryID: historyID, Source: *db, NewName: req.RestoreAs, BackupID: req.BaseBackupID, Target: target,
		NewContainer: databaseContainerName(req.RestoreAs), NewDataVolume: databaseDataVolumeName(req.RestoreAs),
		NewController: databaseControllerName(req.RestoreAs),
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
	if err := runner.Validate(r.Context(), run); err != nil {
		var refusal *backup.MongoPITRRefusal
		if errors.As(err, &refusal) {
			writeError(w, http.StatusConflict, refusal.Error())
			return
		}
		rt.internalError(w, "api: trigger pitr restore: check failed", err, slog.String("name", db.Name))
		return
	}
	env, err := rt.environments.EnvironmentOfDatabase(r.Context(), db.Name)
	if err != nil {
		rt.internalError(w, "api: trigger pitr restore: resolve source environment failed", err, slog.String("name", db.Name))
		return
	}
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
			if derr := rt.databases.DeleteDesiredDatabase(context.WithoutCancel(r.Context()), req.RestoreAs); derr != nil {
				rt.logger.Error("api: trigger pitr restore: delete empty database failed", slog.String("error", derr.Error()), slog.String("name", req.RestoreAs))
			}
			rt.internalError(w, "api: trigger pitr restore: copy environment failed", err, slog.String("name", req.RestoreAs))
			return
		}
	}
	rt.copyDatabaseTLSMode(r.Context(), db.Name, req.RestoreAs)

	started = true
	go func() { //nolint:gosec // deliberately not r.Context(): it is cancelled when this handler returns, which would abort the restore at once
		defer release()
		defer safego.RecoverThen("mongo pitr restore", func() { rt.failPITRRestoreRun(run.Source.Name, historyID) })
		if err := runner.Run(context.Background(), run); err != nil {
			rt.logger.Error("api: pitr restore run failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("database", run.Source.Name), slog.String("new_database", run.NewName))
		}
	}()

	writeJSON(w, http.StatusAccepted, pitrRestoreHistoryResource{
		ID:                  historyID,
		DatabaseName:        db.Name,
		BaseBackupHistoryID: req.BaseBackupID,
		TargetTimestamp:     target.UTC().Format(time.RFC3339),
		Status:              store.BackupStatusRunning,
	})
}
