package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	backupbusy "github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
)

// RestoreHistoryStore is the store surface the restore history handler
// needs.
type RestoreHistoryStore interface {
	ListRestoreHistory(ctx context.Context, databaseName string) ([]store.RestoreHistory, error)
	GetRestoreHistory(ctx context.Context, id string) (store.RestoreHistory, error)
}

// RestoreRunner is the surface the restore trigger handler needs from
// internal/backup.RestoreRunner: run one restore attempt end to end, from
// an already-minted history ID through to a finished
// store.RestoreHistory row. *backup.RestoreRunner satisfies this
// structurally; internal/api never imports internal/backup directly, the
// same boundary BackupRunner's own doc comment describes.
type RestoreRunner interface {
	RunRestore(ctx context.Context, historyID, databaseName, backupHistoryID, engine, containerName string) error
}

// restoreHistoryResource is the wire shape for one restore attempt.
type restoreHistoryResource struct {
	ID           string `json:"id"`
	DatabaseName string `json:"database_name,omitempty"`
	// ServiceName/VolumeName mirror backupHistoryResource's own identical
	// fields (backups.go): set instead of DatabaseName for a volume
	// restore, never alongside it.
	ServiceName     string `json:"service_name,omitempty"`
	VolumeName      string `json:"volume_name,omitempty"`
	BackupHistoryID string `json:"backup_history_id"`
	Status          string `json:"status"`
	Error           string `json:"error,omitempty"`
	StartedAt       string `json:"started_at"`
	FinishedAt      string `json:"finished_at,omitempty"`
	// PausedApps is set only on the answer that starts a restore with pause_apps.
	PausedApps []string `json:"paused_apps,omitempty"`
}

func toRestoreHistoryResource(h store.RestoreHistory) restoreHistoryResource {
	if h.Status == store.BackupStatusRunning {
		// A running row holds a note for the next start, not an error.
		h.Error = ""
	}
	return restoreHistoryResource{
		ID:              h.ID,
		DatabaseName:    h.DatabaseName,
		ServiceName:     h.ServiceName,
		VolumeName:      h.VolumeName,
		BackupHistoryID: h.BackupHistoryID,
		Status:          h.Status,
		Error:           h.Error,
		StartedAt:       h.StartedAt,
		FinishedAt:      h.FinishedAt,
	}
}

type triggerRestoreRequest struct {
	BackupID string `json:"backup_id"`
	// SafetyBackup takes a backup of the current data first and leaves the database untouched if that fails.
	SafetyBackup bool `json:"safety_backup,omitempty"`
	// Databases limits the restore to these databases of the backup; empty restores all of them.
	Databases []string `json:"databases,omitempty"`
	// PauseApps stops the apps that use this database while the restore runs, then starts them again.
	PauseApps bool `json:"pause_apps,omitempty"`
}

// handleTriggerRestore handles POST /api/v1/databases/{name}/restore:
// starts a real restore of name from a previously succeeded backup
// attempt and returns as soon as the attempt is recorded and under way
// (StatusAccepted, the same "this returns once desired state is saved,
// not once it has actually converged" shape handleTriggerBackup already
// establishes for the forward direction). GET .../restores
// (handleListRestoreHistory below) is how a caller finds out whether it
// actually finished.
//
// AbilityRoot, not AbilityWriteSensitive: this is the single most
// destructive endpoint in this API. It overwrites a live database's
// actual data, in place, with no way to undo it short of restoring
// again from a different backup. AbilityWriteSensitive already covers
// triggering an ordinary backup (real work against a real bucket using a
// real stored credential) and creating/deleting a backup target itself;
// a restore is a strictly higher-stakes operation than either, on the
// same tier as node management and placement (PUT .../node,
// POST /nodes/join-tokens), which is why it gets the same AbilityRoot
// gate those routes already use rather than reusing
// AbilityWriteSensitive just because backups live in the same file.
//
// Every validation this handler can do synchronously, it does
// synchronously, before ever starting the goroutine that does the real
// work: a database or backup ID that doesn't exist, or a backup that
// exists but didn't succeed, is reported immediately as a real HTTP
// status the caller can act on, not silently discovered only once
// GET .../restores is polled later. RestoreRunner.RunRestore repeats the
// backup-succeeded check on its own before doing anything (see its own
// doc comment): this handler's check is what makes the difference
// visible to the caller as a proper 409 instead of a "restore" that
// immediately shows up failed in the history list for a reason the
// caller had no chance to see coming.
func (rt *Router) handleTriggerRestore(w http.ResponseWriter, r *http.Request) {
	if rt.restoreRunner == nil {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
		return
	}

	name := r.PathValue("name")

	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: trigger restore: load database failed")
	if !ok || refuseNoBackups(w, db.Engine) {
		return
	}
	if db.Suspended {
		writeError(w, http.StatusConflict, msgRestoreStoppedDatabase)
		return
	}
	if rt.refuseWhileUpgrading(w, r, name) {
		return
	}

	var req triggerRestoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.BackupID == "" {
		writeError(w, http.StatusBadRequest, "backup_id is required")
		return
	}

	backup, err := rt.backupHistory.GetBackupHistory(r.Context(), req.BackupID)
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		writeError(w, http.StatusNotFound, "backup not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: trigger restore: load backup history failed", err, slog.String("backup_id", req.BackupID))
		return
	}
	if !rt.authorizeBackupSource(w, r, backup, name) {
		return
	}
	if backup.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, fmt.Sprintf("backup %q has status %q, only a succeeded backup can be restored from", req.BackupID, backup.Status))
		return
	}

	if refuseForeignBackup(w, db, backup.ID, backup.InstanceID, backup.StartedAt) {
		return
	}

	if refusal, err := rt.restoreSelection(r.Context(), req.BackupID, req.Databases); err != nil {
		rt.internalError(w, "api: trigger restore: check chosen databases failed", err, slog.String("backup_id", req.BackupID))
		return
	} else if refusal != "" {
		writeError(w, http.StatusBadRequest, refusal)
		return
	}

	// The run would only fail later, with a server path in its history row.
	if err := backupbusy.CheckWorkDirSpace(); err != nil {
		rt.logger.Warn("api: trigger restore: disk space check failed", slog.String("error", err.Error()), slog.String("database", name))
		writeError(w, http.StatusInsufficientStorage, "insufficient disk space to restore, nothing was changed. Free up disk space on the server or lower APP_MIN_BACKUP_DISK_MB, then try again.")
		return
	}

	var pause *restorePause
	if req.PauseApps {
		p, ok := rt.planRestorePause(w, r, name)
		if !ok {
			return
		}
		pause = p
	}

	historyID, err := randomRestoreHistoryID()
	if err != nil {
		rt.internalError(w, "api: trigger restore: generate id failed", err)
		return
	}

	var safetyStep func(context.Context) error
	releaseSafety := func() {}
	started := false
	defer func() {
		if !started {
			releaseSafety()
		}
	}()
	if req.SafetyBackup {
		step, release, ok := rt.prepareSafetyBackup(w, r, db)
		if !ok {
			return
		}
		safetyStep, releaseSafety = step, release
	}

	containerName := databaseContainerName(name)
	// Held from here to the end of the run, so a second request gets a conflict at once.
	runCtx, unlock, err := backupbusy.LockRestore(context.Background(), containerName)
	if err != nil {
		writeError(w, http.StatusConflict, "another restore of this database is already running")
		return
	}
	runCtx = backupbusy.WithRestoreDatabases(runCtx, req.Databases)
	// Pause first, so the safety backup holds the last writes.
	if pause != nil {
		safetyStep = pause.before(historyID, safetyStep)
	}
	if safetyStep != nil {
		runCtx = backupbusy.WithPreRestore(runCtx, safetyStep)
	}
	// Marked before the goroutine starts so a scheduled backup cannot slip in between.
	clearBusy, busy := backupbusy.TryMarkRestore(name)
	if busy != nil {
		unlock()
		writeError(w, http.StatusConflict, restoreBusyMessage(busy))
		return
	}
	started = true
	go func() { //nolint:gosec // deliberately not r.Context(): it is cancelled the moment this handler returns, which would abort the restore within microseconds of starting it, the same reasoning handleTriggerBackup's own goroutine gives
		defer releaseSafety()
		defer unlock()
		defer clearBusy()
		if pause != nil {
			// Deferred last so apps come back before the database is released.
			defer pause.resume(context.WithoutCancel(runCtx), historyID)
		}
		defer safego.RecoverThen("database restore", func() { rt.failRestoreRun(historyID) })
		if err := rt.restoreRunner.RunRestore(runCtx, historyID, name, req.BackupID, db.Engine, containerName); err != nil {
			rt.logger.Error("api: restore run failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("database", name))
		}
	}()

	accepted := restoreHistoryResource{
		ID:              historyID,
		DatabaseName:    name,
		BackupHistoryID: req.BackupID,
		Status:          store.BackupStatusRunning,
	}
	if pause != nil {
		accepted.PausedApps = pause.apps
	}
	writeJSON(w, http.StatusAccepted, accepted)
}

const msgBackupBlocksRestore = "a backup of this database is running, wait for it to finish or cancel it first"

// restoreBusyMessage words a refusal from backup.TryMarkRestore.
func restoreBusyMessage(err error) string {
	if errors.Is(err, backupbusy.ErrBackupInProgress) {
		return msgBackupBlocksRestore
	}
	return msgDatabaseBusy
}

const msgRestoreStoppedDatabase = "database is stopped, start it before restoring into it, or restore the backup as a new database"

// handleListRestoreHistory handles GET /api/v1/databases/{name}/restores.
// AbilityRead: passive visibility into attempts already made, the same
// boundary handleListBackupHistory already draws between visibility and
// the mutation that starts one.
func (rt *Router) handleListRestoreHistory(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if _, err := rt.databases.GetDesiredDatabase(r.Context(), name); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: list restore history: load database failed", err, slog.String("name", name))
		return
	}

	history, err := rt.restoreHistory.ListRestoreHistory(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list restore history failed", err, slog.String("name", name))
		return
	}
	notes, err := rt.leftStoppedNotes(r, name)
	if err != nil {
		rt.internalError(w, "api: list restore history: list apps left stopped failed", err, slog.String("name", name))
		return
	}
	out := make([]restoreHistoryResource, 0, len(history))
	for _, h := range history {
		res := toRestoreHistoryResource(h)
		if note := notes[h.ID]; note != "" {
			res.Error = strings.TrimPrefix(res.Error+"; "+note, "; ")
		}
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}

// randomRestoreHistoryID mirrors randomBackupHistoryID's exact shape,
// the same "different resource, different ID space" reasoning that
// function's own doc comment gives, with its own "rsh_" prefix so a
// restore history ID and a backup history ID are never visually
// confusable in a log line or an error message even though the two
// often appear together (a restore attempt's own ID and the backup_id it
// names).
func randomRestoreHistoryID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate restore history id: %w", err)
	}
	return "rsh_" + base64.RawURLEncoding.EncodeToString(buf), nil
}
