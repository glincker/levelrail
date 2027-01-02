package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

// databaseDataVolumeName mirrors internal/reconcile/database's own
// dataVolumeName ("db-" + dbName + "-data"), the same duplicate-the-
// string-format tradeoff databaseContainerName above already makes for
// that package's container-naming convention.
func databaseDataVolumeName(dbName string) string {
	return "db-" + dbName + "-data"
}

// BaseBackupHistoryStore is the store surface the base backup handlers
// need.
type BaseBackupHistoryStore interface {
	ListBaseBackupHistory(ctx context.Context, databaseName string) ([]store.BaseBackupHistory, error)
}

// BaseBackupRunner is the surface the base backup trigger handler needs
// from internal/backup.BaseBackupRunner: run one physical base backup
// attempt end to end. *backup.BaseBackupRunner satisfies this
// structurally; internal/api never imports internal/backup directly
// (databaseContainerName's own doc comment describes this boundary),
// only this narrow interface, wired in by cmd/levelrail at startup.
type BaseBackupRunner interface {
	RunBaseBackup(ctx context.Context, historyID, databaseName, containerName, targetID string) error
}

// PITRRestoreHistoryStore is the store surface the PITR restore history
// handler needs.
type PITRRestoreHistoryStore interface {
	ListPITRRestoreHistory(ctx context.Context, databaseName string) ([]store.PITRRestoreHistory, error)
}

// PITRRestoreRunner is the surface the PITR restore endpoints need from
// internal/backup.PITRRunner: compute the currently recoverable window,
// validate a target timestamp against it, and run one restore attempt
// end to end. *backup.PITRRunner satisfies this structurally, the same
// boundary BaseBackupRunner above describes.
type PITRRestoreRunner interface {
	// WindowBounds returns the same information *backup.PITRRunner.Window
	// does, destructured into plain values instead of that method's own
	// PITRWindow struct: an interface method's return type must be
	// identical across a package boundary, and internal/api never
	// imports internal/backup's types directly (databaseContainerName's
	// own doc comment describes this boundary), so a struct return here
	// would need its own separately-declared, ever-so-slightly duplicate
	// type for no real benefit over returning the three values plain.
	WindowBounds(ctx context.Context, databaseName, containerName string) (hasBaseBackup bool, start, end time.Time, err error)
	ValidateTarget(ctx context.Context, databaseName, containerName string, target time.Time) error
	RunPITRRestore(ctx context.Context, historyID, databaseName, containerName, dataVolumeName, baseBackupHistoryID string, targetTime time.Time) error
}

// MySQLPITRRestoreRunner is the MySQL and MariaDB counterpart of PITRRestoreRunner.
// Their restore lands in a new database, so it takes the new database's names.
type MySQLPITRRestoreRunner interface {
	WindowBounds(ctx context.Context, databaseName, containerName string) (hasBaseBackup bool, start, end time.Time, err error)
	ValidateTarget(ctx context.Context, databaseName, containerName string, target time.Time) error
	RunPITRCloneRestore(ctx context.Context, historyID, sourceName, newName, baseBackupHistoryID, engine, sourceContainer, newContainer, newController string, target time.Time) error
}

type pitrWindower interface {
	WindowBounds(ctx context.Context, databaseName, containerName string) (hasBaseBackup bool, start, end time.Time, err error)
}

const (
	pitrRestoreModeInPlace     = "in_place"
	pitrRestoreModeNewDatabase = "new_database"
)

func pitrRestoreMode(engine string) string {
	if isMySQLFamilyEngine(engine) {
		return pitrRestoreModeNewDatabase
	}
	return pitrRestoreModeInPlace
}

func (rt *Router) pitrRestoreModes(db *store.DesiredDatabase) []string {
	if isMySQLFamilyEngine(db.Engine) {
		return []string{pitrRestoreModeNewDatabase}
	}
	// Restores run on the control plane's Docker daemon only.
	if !rt.isLocalNode(db.NodeID) {
		return []string{}
	}
	modes := []string{pitrRestoreModeInPlace}
	if _, ok := rt.pitrRestoreRunner.(PostgresPITRCloneRunner); ok {
		modes = append(modes, pitrRestoreModeNewDatabase)
	}
	return modes
}

func isMySQLFamilyEngine(engine string) bool {
	return engine == store.EngineMySQL || engine == store.EngineMariaDB
}

func toBaseBackupHistoryResource(h store.BaseBackupHistory) baseBackupHistoryResource {
	return baseBackupHistoryResource{
		ID:           h.ID,
		DatabaseName: h.DatabaseName,
		TargetID:     h.TargetID,
		LSN:          h.LSN,
		SizeBytes:    h.SizeBytes,
		Status:       h.Status,
		Error:        h.Error,
		StartedAt:    h.StartedAt,
		FinishedAt:   h.FinishedAt,
	}
}

type baseBackupHistoryResource struct {
	ID           string `json:"id"`
	DatabaseName string `json:"database_name"`
	TargetID     string `json:"target_id"`
	LSN          string `json:"lsn,omitempty"`
	SizeBytes    int64  `json:"size_bytes"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
	StartedAt    string `json:"started_at"`
	FinishedAt   string `json:"finished_at,omitempty"`
}

type pitrStatusResource struct {
	Engine string `json:"engine"`
	// RestoreMode is in_place (Postgres) or new_database (MySQL, MariaDB).
	RestoreMode string `json:"restore_mode"`
	// RestoreModes lists every mode a restore of this database accepts.
	RestoreModes  []string `json:"restore_modes"`
	Enabled       bool     `json:"enabled"`
	EnabledAt     string   `json:"enabled_at,omitempty"`
	HasBaseBackup bool     `json:"has_base_backup"`
	WindowStart   string   `json:"window_start,omitempty"`
	WindowEnd     string   `json:"window_end,omitempty"`
	WindowError   string   `json:"window_error,omitempty"`
	// BaseBackupSchedule and BaseBackupTargetID describe the independent base
	// backup cron; empty means a base backup follows each scheduled dump.
	BaseBackupSchedule string `json:"base_backup_schedule,omitempty"`
	BaseBackupTargetID string `json:"base_backup_target_id,omitempty"`
	// WALShip reports shipping of the WAL archive to the backup target; nil
	// when no shipping pass has run yet for this database.
	WALShip *walShipResource `json:"wal_ship,omitempty"`
}

type walShipResource struct {
	LastAttemptAt string `json:"last_attempt_at,omitempty"`
	LastSuccessAt string `json:"last_success_at,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	Shipped       int    `json:"shipped"`
	TargetID      string `json:"target_id,omitempty"`
}

// WALShipStatusSource reports the last WAL shipping outcome per database.
type WALShipStatusSource interface {
	WALShipStatus(databaseName string) (backup.WALShipStatus, bool)
}

func toWALShipResource(st backup.WALShipStatus) *walShipResource {
	res := &walShipResource{LastError: st.LastError, Shipped: st.Shipped, TargetID: st.TargetID}
	if !st.LastAttemptAt.IsZero() {
		res.LastAttemptAt = st.LastAttemptAt.UTC().Format(time.RFC3339)
	}
	if !st.LastSuccessAt.IsZero() {
		res.LastSuccessAt = st.LastSuccessAt.UTC().Format(time.RFC3339)
	}
	return res
}

// SetWALShipStatus attaches the source "pitr status" reads shipping state from.
func (rt *Router) SetWALShipStatus(src WALShipStatusSource) { rt.walShipStatus = src }

type pitrRestoreHistoryResource struct {
	ID                  string `json:"id"`
	DatabaseName        string `json:"database_name"`
	BaseBackupHistoryID string `json:"base_backup_history_id"`
	TargetTimestamp     string `json:"target_timestamp"`
	Status              string `json:"status"`
	Error               string `json:"error,omitempty"`
	StartedAt           string `json:"started_at"`
	FinishedAt          string `json:"finished_at,omitempty"`
}

func toPITRRestoreHistoryResource(h store.PITRRestoreHistory) pitrRestoreHistoryResource {
	return pitrRestoreHistoryResource{
		ID:                  h.ID,
		DatabaseName:        h.DatabaseName,
		BaseBackupHistoryID: h.BaseBackupHistoryID,
		TargetTimestamp:     h.TargetTimestamp,
		Status:              h.Status,
		Error:               h.Error,
		StartedAt:           h.StartedAt,
		FinishedAt:          h.FinishedAt,
	}
}

// enablePITRRequest is the optional body of POST .../pitr. A nil
// BaseBackupSchedule leaves the base backup schedule unchanged and an empty
// one clears it.
type enablePITRRequest struct {
	BaseBackupSchedule *string `json:"base_backup_schedule,omitempty"`
	BaseBackupTargetID string  `json:"base_backup_target_id,omitempty"`
}

// baseBackupScheduleSetter is the optional store method behind the base
// backup schedule, kept off the shared databases interface.
type baseBackupScheduleSetter interface {
	SetDatabaseBaseBackupSchedule(ctx context.Context, name, schedule, targetID string) error
}

// refuseAgentTarget answers 400 when targetID is a node directory, which WAL and base backups cannot use.
func (rt *Router) refuseAgentTarget(w http.ResponseWriter, r *http.Request, targetID string) bool {
	if targetID == "" {
		return false
	}
	target, err := rt.backupTargets.GetBackupTarget(r.Context(), targetID)
	if err != nil || !strings.HasPrefix(target.Endpoint, store.AgentEndpointScheme) {
		return false
	}
	writeError(w, http.StatusBadRequest, "point-in-time restore needs an S3 compatible backup target, not a node directory: pick an S3 target first")
	return true
}

// applyBaseBackupSchedule validates and stores req's schedule, writing the
// error response itself and returning false on failure.
func (rt *Router) applyBaseBackupSchedule(w http.ResponseWriter, r *http.Request, db *store.DesiredDatabase, req enablePITRRequest) bool {
	schedule := *req.BaseBackupSchedule
	targetID := req.BaseBackupTargetID
	if schedule != "" {
		if err := cronexpr.Validate(schedule, time.UTC, time.Now()); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid base_backup_schedule: %s", err.Error()))
			return false
		}
		if targetID == "" {
			targetID = db.BackupTargetID
		}
		if targetID == "" {
			writeError(w, http.StatusBadRequest, "base_backup_target_id is required when the database has no backup target")
			return false
		}
		if rt.refuseAgentTarget(w, r, targetID) || rt.refuseAzureTarget(w, r, targetID, "a base backup") {
			return false
		}
		if !rt.loadBackupTarget(w, r, targetID, "api: set base backup schedule: load backup target failed", db.BackupTargetID, db.BaseBackupTargetID) {
			return false
		}
	} else {
		targetID = ""
	}
	setter, ok := rt.databases.(baseBackupScheduleSetter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "base backup schedules are not supported by this store")
		return false
	}
	if err := setter.SetDatabaseBaseBackupSchedule(r.Context(), db.Name, schedule, targetID); err != nil {
		rt.internalError(w, "api: set base backup schedule failed", err, slog.String("name", db.Name))
		return false
	}
	return true
}

// handleEnablePITR handles POST /api/v1/databases/{name}/pitr: turns on
// WAL archiving going forward, never retroactive (docs/managing-databases.md).
// Only Postgres supports PITR today; any other engine is rejected with
// 400 rather than silently accepted and never actually archiving.
func (rt *Router) handleEnablePITR(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: enable pitr: load database failed")
	if !ok {
		return
	}
	if db.Engine != store.EnginePostgres && !isMySQLFamilyEngine(db.Engine) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("point-in-time restore is only supported for postgres, mysql and mariadb, not %q", db.Engine))
		return
	}

	var req enablePITRRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDecodeBodyBytes)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, msgInvalidRequestBody)
			return
		}
	}
	// Clearing the base backup schedule needs no usable target and never turns PITR on.
	if req.BaseBackupSchedule != nil && *req.BaseBackupSchedule == "" {
		// With PITR on, clearing sends base backups and WAL back to the dump target.
		if db.PITREnabled && (rt.refuseAgentTarget(w, r, db.BackupTargetID) || rt.refuseAzureTarget(w, r, db.BackupTargetID, "point-in-time restore")) {
			return
		}
		if rt.applyBaseBackupSchedule(w, r, db, req) {
			rt.reloadAndWriteDatabase(w, r, name, "clear base backup schedule")
		}
		return
	}
	// Restore runs on the control plane's Docker only, so WAL from another node could never be restored.
	if db.Engine == store.EnginePostgres && !db.PITREnabled && !rt.isLocalNode(db.NodeID) {
		writeError(w, http.StatusConflict, "point-in-time restore works only on the control plane's own node. Use scheduled backups or move the database there. Nothing was changed")
		return
	}
	// WAL ships to the base backup target, which defaults to the database's own.
	if rt.refuseAgentTarget(w, r, cmp.Or(req.BaseBackupTargetID, db.BaseBackupTargetID, db.BackupTargetID)) {
		return
	}
	// Without a new schedule a target in the request is not stored, so check the one in use too.
	if req.BaseBackupSchedule == nil && rt.refuseAgentTarget(w, r, cmp.Or(db.BaseBackupTargetID, db.BackupTargetID)) {
		return
	}
	if rt.refuseAzureTarget(w, r, cmp.Or(req.BaseBackupTargetID, db.BaseBackupTargetID, db.BackupTargetID), "point-in-time restore") {
		return
	}
	if req.BaseBackupSchedule != nil && !rt.applyBaseBackupSchedule(w, r, db, req) {
		return
	}
	if db.PITREnabled && req.BaseBackupSchedule != nil {
		rt.reloadAndWriteDatabase(w, r, name, "set base backup schedule")
		return
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if err := rt.databases.SetDatabasePITR(r.Context(), name, true, now); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: enable pitr failed", err, slog.String("name", name))
		return
	}

	rt.reloadAndWriteDatabase(w, r, name, "enable pitr")
}

// handleDisablePITR handles DELETE /api/v1/databases/{name}/pitr: turns
// WAL archiving back off. Existing base backups and already-archived WAL
// stay on disk (this never deletes anything, only stops adding to it),
// so a database can still be restored to any point up through when this
// was called; only points after this call become unreachable.
func (rt *Router) handleDisablePITR(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if err := rt.databases.SetDatabasePITR(r.Context(), name, false, ""); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: disable pitr failed", err, slog.String("name", name))
		return
	}

	rt.reloadAndWriteDatabase(w, r, name, "disable pitr")
}

// handleGetPITRStatus handles GET /api/v1/databases/{name}/pitr: whether
// PITR is enabled and, if so, the currently recoverable window.
// WindowError is populated instead of failing the whole request when the
// window can't be computed right now (most commonly: the container isn't
// running); Enabled/EnabledAt/HasBaseBackup are still useful either way.
func (rt *Router) handleGetPITRStatus(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: get pitr status: load database failed")
	if !ok {
		return
	}

	resource := pitrStatusResource{Enabled: db.PITREnabled, EnabledAt: db.PITREnabledAt, BaseBackupSchedule: db.BaseBackupSchedule, BaseBackupTargetID: db.BaseBackupTargetID}
	var windows pitrWindower
	if isMySQLFamilyEngine(db.Engine) {
		if rt.mysqlPITRRestoreRunner != nil {
			windows = rt.mysqlPITRRestoreRunner
		}
	} else if rt.pitrRestoreRunner != nil {
		windows = rt.pitrRestoreRunner
	}
	resource.Engine = db.Engine
	resource.RestoreMode = pitrRestoreMode(db.Engine)
	resource.RestoreModes = rt.pitrRestoreModes(db)
	if db.PITREnabled && windows != nil {
		hasBaseBackup, start, end, err := windows.WindowBounds(r.Context(), name, databaseContainerName(name))
		if err != nil {
			resource.WindowError = err.Error()
		} else {
			resource.HasBaseBackup = hasBaseBackup
			resource.WindowStart = start.UTC().Format(time.RFC3339)
			resource.WindowEnd = end.UTC().Format(time.RFC3339)
		}
	}

	if db.PITREnabled && rt.walShipStatus != nil {
		if st, ok := rt.walShipStatus.WALShipStatus(name); ok {
			resource.WALShip = toWALShipResource(st)
		}
	}

	writeJSON(w, http.StatusOK, resource)
}

type triggerBaseBackupRequest struct {
	TargetID string `json:"target_id"`
}

// handleTriggerBaseBackup handles POST /api/v1/databases/{name}/base-backups:
// starts a real physical base backup of name to the target named in the
// request body, the point-in-time-restore counterpart of
// handleTriggerBackup (backups.go). Same StatusAccepted-before-the-work-
// finishes shape, same AbilityWriteSensitive tier: real work against a
// real bucket using a real, previously-stored credential, no more
// destructive than an ordinary backup.
func (rt *Router) handleTriggerBaseBackup(w http.ResponseWriter, r *http.Request) {
	if rt.baseBackupRunner == nil {
		writeError(w, http.StatusNotImplemented, "backups are not configured on this control plane (no master key set)")
		return
	}

	name := r.PathValue("name")

	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: trigger base backup: load database failed")
	if !ok {
		return
	}
	if !db.PITREnabled {
		writeError(w, http.StatusConflict, "point-in-time restore is not enabled for this database")
		return
	}

	var req triggerBaseBackupRequest
	if !decodeOptionalReq(w, r, &req) {
		return
	}
	if req.TargetID == "" {
		req.TargetID = cmp.Or(db.BaseBackupTargetID, db.BackupTargetID)
	}

	if rt.refuseAzureTarget(w, r, req.TargetID, "a base backup") {
		return
	}

	endRun, free := backup.TryClaimBackup(name)
	if !free {
		writeError(w, http.StatusConflict, msgBackupBusyDatabase)
		return
	}
	historyID, ok := rt.prepareBackupTrigger(w, r, req.TargetID, "api: trigger base backup", db.BackupTargetID, db.BaseBackupTargetID)
	if !ok {
		endRun()
		return
	}

	containerName := databaseContainerName(name)
	go func() { //nolint:gosec // deliberately not r.Context(): see handleTriggerBackup's own identical reasoning, backups.go
		defer endRun()
		defer safego.RecoverThen("base backup run", func() { rt.failBaseBackupRun(name, historyID) })
		if err := rt.baseBackupRunner.RunBaseBackup(context.Background(), historyID, name, containerName, req.TargetID); err != nil {
			rt.logger.Error("api: base backup run failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("database", name))
		}
	}()

	writeJSON(w, http.StatusAccepted, baseBackupHistoryResource{
		ID:           historyID,
		DatabaseName: name,
		TargetID:     req.TargetID,
		Status:       store.BackupStatusRunning,
	})
}

// handleListBaseBackupHistory handles GET /api/v1/databases/{name}/base-backups.
func (rt *Router) handleListBaseBackupHistory(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: list base backup history: load database failed"); !ok {
		return
	}

	history, err := rt.baseBackupHistory.ListBaseBackupHistory(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list base backup history failed", err, slog.String("name", name))
		return
	}
	out := make([]baseBackupHistoryResource, 0, len(history))
	for _, h := range history {
		out = append(out, toBaseBackupHistoryResource(h))
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}

type triggerPITRRestoreRequest struct {
	BaseBackupID string `json:"base_backup_id"`
	TargetTime   string `json:"target_time"`
	// RestoreAs names a new database to restore into. Required for MySQL and MariaDB; Postgres restores in place without it.
	RestoreAs string `json:"restore_as,omitempty"`
}

// handleTriggerPITRRestore handles POST /api/v1/databases/{name}/pitr-restore:
// starts a real point-in-time restore to target_time. AbilityRoot, the
// same tier handleTriggerRestore uses and for the same reason. Validated
// synchronously (target_time outside the recoverable window is 409
// immediately) so a bad request never reaches Postgres's own recovery,
// which would hang rather than fail on one (ADR 016).
func (rt *Router) handleTriggerPITRRestore(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: trigger pitr restore: load database failed")
	if !ok {
		return
	}
	if isMySQLFamilyEngine(db.Engine) {
		rt.handleTriggerMySQLPITRRestore(w, r, db)
		return
	}
	if db.Engine == store.EngineMongoDB {
		rt.handleTriggerMongoPITRRestore(w, r, db)
		return
	}
	if rt.pitrRestoreRunner == nil {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
		return
	}
	if !db.PITREnabled {
		writeError(w, http.StatusConflict, "point-in-time restore is not enabled for this database")
		return
	}

	var req triggerPITRRestoreRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.BaseBackupID == "" {
		writeError(w, http.StatusBadRequest, "base_backup_id is required")
		return
	}
	if rt.refuseForeignBaseBackup(w, r, db, req.BaseBackupID) {
		return
	}
	target, err := time.Parse(time.RFC3339, req.TargetTime)
	if err != nil {
		writeError(w, http.StatusBadRequest, "target_time must be an RFC3339 timestamp")
		return
	}

	if rt.refuseTargetBeforeBackup(w, r, db, req.BaseBackupID, target) {
		return
	}

	if req.RestoreAs != "" {
		rt.handlePostgresPITRClone(w, r, db, req, target)
		return
	}

	if !rt.isLocalNode(db.NodeID) {
		writeError(w, http.StatusConflict, "point-in-time restore is only supported for databases on the control plane's own node, nothing was changed")
		return
	}
	// Restoring in place rewrites the volume and starts the database, both owned by an open upgrade.
	if rt.refuseWhileUpgrading(w, r, name) {
		return
	}

	containerName := databaseContainerName(name)
	if err := rt.pitrRestoreRunner.ValidateTarget(r.Context(), name, containerName, target); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}

	historyID, err := randomPITRRestoreHistoryID()
	if err != nil {
		rt.internalError(w, "api: trigger pitr restore: generate id failed", err)
		return
	}

	dataVolumeName := databaseDataVolumeName(name)
	runCtx, unlock, lerr := backup.LockRestore(context.Background(), containerName)
	if lerr != nil {
		writeError(w, http.StatusConflict, "another restore of this database is already running")
		return
	}
	// Marked before the goroutine starts so a scheduled backup cannot slip in between.
	clearBusy, busy := backup.TryMarkRestore(name)
	if busy != nil {
		unlock()
		writeError(w, http.StatusConflict, restoreBusyMessage(busy))
		return
	}
	go func() { //nolint:gosec // deliberately not r.Context(): see handleTriggerRestore's own identical reasoning, restore.go
		defer unlock()
		defer clearBusy()
		defer safego.RecoverThen("pitr restore", func() { rt.failPITRRestoreRun(name, historyID) })
		if err := rt.pitrRestoreRunner.RunPITRRestore(runCtx, historyID, name, containerName, dataVolumeName, req.BaseBackupID, target); err != nil {
			rt.logger.Error("api: pitr restore run failed", slog.String("error", err.Error()), slog.String("id", historyID), slog.String("database", name))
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

// handleListPITRRestoreHistory handles GET /api/v1/databases/{name}/pitr-restores.
func (rt *Router) handleListPITRRestoreHistory(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	if _, ok := rt.loadDatabaseForRunner(w, r, name, "api: list pitr restore history: load database failed"); !ok {
		return
	}

	history, err := rt.pitrRestoreHistory.ListPITRRestoreHistory(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list pitr restore history failed", err, slog.String("name", name))
		return
	}
	out := make([]pitrRestoreHistoryResource, 0, len(history))
	for _, h := range history {
		out = append(out, toPITRRestoreHistoryResource(h))
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, ctxListMaxLimit(r.Context())))
}

// randomPITRRestoreHistoryID mirrors randomRestoreHistoryID's exact
// shape (restore.go), with its own "pitr_" prefix so a PITR restore
// history ID is never visually confusable with an ordinary restore's.
func randomPITRRestoreHistoryID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate pitr restore history id: %w", err)
	}
	return "pitr_" + base64.RawURLEncoding.EncodeToString(buf), nil
}
