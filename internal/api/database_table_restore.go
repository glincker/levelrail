package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/dbsessions"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// AuditActionTableRestore marks one table copied from a backup into a new table.
	AuditActionTableRestore = "database.restore_table"

	tableRestoreBodyLimit    = 16 << 10
	tableRestoreProbeTimeout = 30 * time.Second
	// tableRestoreKeep bounds the finished runs kept in memory.
	tableRestoreKeep = 100
	defaultPGSchema  = "public"
)

// tableRestorer is the optional protection surface that restores one table.
type tableRestorer interface {
	StartTableRestore(ctx context.Context, id string, s backup.TableRestoreSpec, live backup.TableRestoreLive, done func(rows int64, err error)) error
}

type tableRestoreRequest struct {
	BackupID string `json:"backup_id"`
	// Schema defaults to public.
	Schema string `json:"schema,omitempty"`
	Table  string `json:"table"`
	// NewTable is chosen by the dry run when empty; the run itself needs the reviewed name.
	NewTable string `json:"new_table,omitempty"`
	DryRun   bool   `json:"dry_run,omitempty"`
	// PlanHash comes from the dry run; the run is refused when the plan changed since.
	PlanHash string `json:"plan_hash,omitempty"`
	// Confirm must equal the database name unless DryRun is set.
	Confirm string `json:"confirm,omitempty"`
}

type tableRestorePlan struct {
	DatabaseName string `json:"database_name"`
	BackupID     string `json:"backup_id"`
	BackupTaken  string `json:"backup_taken_at"`
	Schema       string `json:"schema"`
	Table        string `json:"table"`
	NewTable     string `json:"new_table"`
	// TableExists says whether the original is still there; it is never written either way.
	TableExists bool `json:"table_exists"`
	// EstimatedRows is the original's size today, missing when the database has no estimate.
	EstimatedRows *int64 `json:"estimated_rows,omitempty"`
	ScratchBytes  int64  `json:"scratch_bytes"`
	// NotCopied lists what the new table leaves out.
	NotCopied []string `json:"not_copied"`
	PlanHash  string   `json:"plan_hash"`

	// rules is the masking ruleset the plan was checked against.
	rules string
}

type tableRestoreResource struct {
	ID           string `json:"id"`
	DatabaseName string `json:"database_name"`
	BackupID     string `json:"backup_id"`
	Schema       string `json:"schema"`
	Table        string `json:"table"`
	NewTable     string `json:"new_table"`
	Status       string `json:"status"`
	// Rows is set once the copy succeeded.
	Rows       *int64 `json:"rows,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`

	instance string
}

// tableRestoreRuns keeps this process's runs, newest first. A restart ends every run; the comment on
// a new table names the run that made it.
type tableRestoreRuns struct {
	mu   sync.Mutex
	rows []tableRestoreResource
}

func (t *tableRestoreRuns) add(row tableRestoreResource) {
	// ref: 8ea8a7b27afc
	t.mu.Lock()
	defer t.mu.Unlock()
	kept := []tableRestoreResource{row}
	for _, old := range t.rows {
		if len(kept) < tableRestoreKeep || old.Status == store.BackupStatusRunning {
			kept = append(kept, old)
		}
	}
	t.rows = kept
}

func (t *tableRestoreRuns) finish(id string, rows int64, runErr error, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.rows {
		if t.rows[i].ID != id {
			continue
		}
		row := &t.rows[i]
		row.Status, row.FinishedAt = store.BackupStatusSucceeded, at.UTC().Format(time.RFC3339)
		if runErr != nil {
			row.Status, row.Error = store.BackupStatusFailed, runErr.Error()
			return
		}
		row.Rows = &rows
	}
}

func (t *tableRestoreRuns) list(db *store.DesiredDatabase) []tableRestoreResource {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := []tableRestoreResource{}
	for _, row := range t.rows {
		if row.DatabaseName == db.Name && row.instance == db.InstanceID {
			out = append(out, row)
		}
	}
	return out
}

// tableRestoreSource loads the database and a backup it owns, and answers any refusal itself.
func (rt *Router) tableRestoreSource(w http.ResponseWriter, r *http.Request, backupID string) (*store.DesiredDatabase, store.BackupHistory, docker.Runtime, bool) {
	var none store.BackupHistory
	name := r.PathValue("name")
	db, ok := rt.loadDatabaseForRunner(w, r, name, "api: restore table: load database failed")
	if !ok {
		return nil, none, nil, false
	}
	if db.Engine != store.EnginePostgres {
		writeError(w, http.StatusBadRequest, "restoring one table is available for postgres databases; restore other engines as a new database")
		return nil, none, nil, false
	}
	if db.Suspended {
		writeError(w, http.StatusConflict, "database is stopped, start it before restoring a table into it")
		return nil, none, nil, false
	}
	bh, err := rt.backupHistory.GetBackupHistory(r.Context(), backupID)
	// One answer for both, so an id of another database reveals nothing.
	if errors.Is(err, store.ErrBackupHistoryNotFound) || (err == nil && bh.DatabaseName != name) {
		writeError(w, http.StatusNotFound, "this database has no such backup")
		return nil, none, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: restore table: load backup history failed", err, slog.String("backup_id", backupID))
		return nil, none, nil, false
	}
	if bh.Status != store.BackupStatusSucceeded {
		writeError(w, http.StatusConflict, fmt.Sprintf("backup %q has status %q, only a succeeded backup can be restored from", bh.ID, bh.Status))
		return nil, none, nil, false
	}
	if refuseForeignBackup(w, db, bh.ID, bh.InstanceID, bh.StartedAt) {
		return nil, none, nil, false
	}
	runtime, err := rt.execRuntime(db.NodeID)
	if err != nil {
		rt.logger.Error("api: restore table: resolve node runtime failed", slog.String("error", err.Error()), slog.String("database", name), slog.String("node_id", db.NodeID))
		writeError(w, http.StatusBadGateway, "the database's node is not currently reachable")
		return nil, none, nil, false
	}
	return db, bh, runtime, true
}

// planTableRestore reads the live database and answers any refusal itself.
func (rt *Router) planTableRestore(w http.ResponseWriter, r *http.Request, db *store.DesiredDatabase, bh store.BackupHistory, runtime docker.Runtime, spec *backup.TableRestoreSpec) (tableRestorePlan, bool) {
	now, chosen := time.Now().UTC(), spec.NewTable != ""
	if !chosen {
		spec.NewTable = backup.RestoredTableName(spec.Table, "_restored_"+now.Format("20060102"))
	}
	if err := spec.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return tableRestorePlan{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), tableRestoreProbeTimeout)
	defer cancel()
	facts, err := backup.InspectLiveTable(ctx, runtime, databaseContainerName(db.Name), *spec)
	if err == nil && facts.NewTableExists && !chosen {
		spec.NewTable = backup.RestoredTableName(spec.Table, "_restored_"+now.Format("20060102_150405"))
		facts, err = backup.InspectLiveTable(ctx, runtime, databaseContainerName(db.Name), *spec)
	}
	if err != nil {
		rt.logger.Warn("api: restore table: read database failed", slog.String("database", db.Name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not read the database; is it running?")
		return tableRestorePlan{}, false
	}
	switch {
	case !facts.SchemaExists:
		writeError(w, http.StatusConflict, fmt.Sprintf("the database has no schema %q, create it first", spec.Schema))
		return tableRestorePlan{}, false
	case facts.NewTableExists:
		writeError(w, http.StatusConflict, fmt.Sprintf("%s.%s already exists and is never replaced, choose another name", spec.Schema, spec.NewTable))
		return tableRestorePlan{}, false
	}
	rules, err := rt.refuseMaskedTable(r.Context(), db.Name, append(facts.Family, backup.TableName{spec.Schema, spec.Table}), !facts.TableExists)
	if errors.Is(err, errTableMasked) {
		writeCodedError(w, http.StatusConflict, "table_masked", err.Error())
		return tableRestorePlan{}, false
	}
	if err != nil {
		rt.internalError(w, "api: restore table: read masking rules failed", err, slog.String("database", db.Name))
		return tableRestorePlan{}, false
	}
	if err := backup.CheckTableRestoreSpace(facts, bh); err != nil {
		writeError(w, http.StatusInsufficientStorage, err.Error())
		return tableRestorePlan{}, false
	}
	plan := tableRestorePlan{
		DatabaseName: db.Name, BackupID: bh.ID, BackupTaken: bh.StartedAt, Schema: spec.Schema, Table: spec.Table, NewTable: spec.NewTable,
		rules: rules, TableExists: facts.TableExists, ScratchBytes: backup.ScratchBytesNeeded(facts.DatabaseBytes, bh), NotCopied: backup.TableRestoreSkips,
	}
	if facts.EstimatedRows >= 0 {
		plan.EstimatedRows = &facts.EstimatedRows
	}
	// Row and size estimates move all the time, so they are shown but not part of the hash.
	sum := sha256.Sum256(fmt.Appendf(nil, "%q", []string{db.Name, db.InstanceID, db.Version, db.NodeID, bh.ID, bh.ChecksumSHA256,
		spec.Schema, spec.Table, spec.NewTable, fmt.Sprint(facts.TableExists), rules}))
	plan.PlanHash = hex.EncodeToString(sum[:])
	return plan, true
}

// handleRestoreDatabaseTable copies one table of a backup into a new table of the same database, or
// with dry_run only shows the plan. The original table is never written. It needs root, the reviewed
// plan and the database name, like the other routes that write into a live database.
func (rt *Router) handleRestoreDatabaseTable(w http.ResponseWriter, r *http.Request) {
	runner, ok := rt.backupProtection.(tableRestorer)
	if !ok || rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "restores are not configured on this control plane (no master key set)")
		return
	}
	req, ok := decodeJSON[tableRestoreRequest](w, r, tableRestoreBodyLimit, decodeStrict())
	if !ok {
		return
	}
	req.DryRun = wantsDryRun(r, req.DryRun)
	if req.BackupID == "" || req.Table == "" {
		writeError(w, http.StatusBadRequest, "backup_id and table are required")
		return
	}
	if !req.DryRun {
		if req.Confirm != r.PathValue("name") {
			writeError(w, http.StatusBadRequest, "confirm must equal the database name to add a table to it")
			return
		}
		if req.NewTable == "" || req.PlanHash == "" {
			writeError(w, http.StatusBadRequest, "new_table and plan_hash are required, take both from a dry run")
			return
		}
	}
	if req.Schema == "" {
		req.Schema = defaultPGSchema
	}
	db, bh, runtime, ok := rt.tableRestoreSource(w, r, req.BackupID)
	if !ok {
		return
	}
	spec := backup.TableRestoreSpec{BackupID: bh.ID, Schema: req.Schema, Table: req.Table, NewTable: req.NewTable}
	plan, ok := rt.planTableRestore(w, r, db, bh, runtime, &spec)
	if !ok {
		return
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if req.PlanHash != plan.PlanHash {
		writeCodedError(w, http.StatusConflict, "plan_changed", "the plan changed since you reviewed it, review it again")
		return
	}
	rt.startTableRestore(w, r, runner, db, runtime, spec, plan)
}

func (rt *Router) startTableRestore(w http.ResponseWriter, r *http.Request, runner tableRestorer, db *store.DesiredDatabase, runtime docker.Runtime, spec backup.TableRestoreSpec, plan tableRestorePlan) {
	id, err := randomTableRestoreID()
	if err != nil {
		rt.internalError(w, "api: restore table: generate id failed", err)
		return
	}
	container := databaseContainerName(db.Name)
	// Held to the end of the run, so no restore, import or scheduled backup overlaps the copy.
	runCtx, unlock, err := backup.LockRestore(context.WithoutCancel(r.Context()), container)
	if err != nil {
		writeError(w, http.StatusConflict, "another restore of this database is already running")
		return
	}
	clearBusy, free := backup.TryMarkImport(backup.DatabaseBusyKey(db.Name))
	if !free {
		unlock()
		writeError(w, http.StatusConflict, msgDatabaseBusy)
		return
	}
	row := tableRestoreResource{
		ID: id, DatabaseName: db.Name, BackupID: spec.BackupID, Schema: spec.Schema, Table: spec.Table, NewTable: spec.NewTable,
		Status: store.BackupStatusRunning, StartedAt: time.Now().UTC().Format(time.RFC3339), instance: db.InstanceID,
	}
	started, entry := row, rt.tableRestoreAudit(r, row)
	live := backup.TableRestoreLive{Runtime: runtime, Container: container, Recheck: rt.sameLiveDatabase(*db, plan.rules, !plan.TableExists)}
	// The run may end before this returns, so its row has to exist first.
	rt.tableRestores.add(row)
	err = runner.StartTableRestore(runCtx, id, spec, live, func(rows int64, runErr error) {
		defer unlock()
		defer clearBusy()
		status, ended := http.StatusOK, entry
		if runErr == nil {
			row.Rows = &rows
			ended.Detail = tableRestoreAuditDetail(row)
		} else {
			status = http.StatusInternalServerError
			rt.logger.Error("api: restore table failed", slog.String("error", runErr.Error()), slog.String("id", id), slog.String("database", db.Name))
		}
		rt.saveTableRestoreAudit(ended, status)
		rt.tableRestores.finish(id, rows, runErr, time.Now())
	})
	if err != nil {
		unlock()
		clearBusy()
		rt.tableRestores.finish(id, 0, err, time.Now())
		if errors.Is(err, backup.ErrDrillBusy) || errors.Is(err, backup.ErrDrillCapacity) {
			writeError(w, http.StatusTooManyRequests, err.Error())
			return
		}
		rt.internalError(w, "api: restore table: start failed", err, slog.String("database", db.Name))
		return
	}
	rt.saveTableRestoreAudit(entry, http.StatusAccepted)
	writeJSON(w, http.StatusAccepted, started)
}

var errTableMasked = errors.New("this table has masking rules, and a copy under a new name would not be covered by them: restore the backup as a new database instead")

// refuseMaskedTable returns the ruleset it checked, and an error when a rule covers one of tables or
// when the rules cannot be read. Masking rules live on the root of a branch tree. A rule is often
// removed along with its table, so every earlier version counts too when the table is gone.
func (rt *Router) refuseMaskedTable(ctx context.Context, database string, tables []backup.TableName, gone bool) (string, error) {
	ms, ok := rt.databases.(maskingStore)
	if !ok {
		return "", errors.New("masking rules are not available on this control plane")
	}
	root := database
	if bs, ok := rt.databases.(branchAPIStore); ok {
		var err error
		if root, _, err = branchTreeRoot(ctx, bs, database); err != nil {
			return "", fmt.Errorf("read masking rules: %w", err)
		}
	}
	latest, rows, found, err := ms.GetLatestMaskingRuleset(ctx, root)
	if err != nil {
		return "", fmt.Errorf("read masking rules: %w", err)
	}
	if !found {
		return "none", nil
	}
	for version := latest.Version; ; {
		rules, err := dbmask.FromStored(rows)
		if err != nil {
			return "", fmt.Errorf("read masking rules: %w", err)
		}
		if rulesCover(rules, tables) {
			return "", errTableMasked
		}
		version--
		if !gone || version < 1 {
			return fmt.Sprintf("%s@%d", latest.ID, latest.Version), nil
		}
		if _, rows, err = ms.GetMaskingRuleset(ctx, root, version); err != nil {
			return "", fmt.Errorf("read masking rules version %d: %w", version, err)
		}
	}
}

func rulesCover(rules []dbmask.Rule, tables []backup.TableName) bool {
	return slices.ContainsFunc(rules, func(ru dbmask.Rule) bool {
		return slices.Contains(tables, backup.TableName{cmp.Or(ru.Schema, defaultPGSchema), ru.Table})
	})
}

// sameLiveDatabase stops the write when the reviewed database was replaced, moved, upgraded or stopped
// meanwhile, or when its masking rules changed or cover the table as the backup has it.
func (rt *Router) sameLiveDatabase(reviewed store.DesiredDatabase, rules string, gone bool) func(context.Context, []backup.TableName) error {
	return func(ctx context.Context, family []backup.TableName) error {
		now, err := rt.databases.GetDesiredDatabase(ctx, reviewed.Name)
		if err != nil {
			return fmt.Errorf("load the database again: %w", err)
		}
		if now.InstanceID != reviewed.InstanceID || now.NodeID != reviewed.NodeID || now.Version != reviewed.Version || now.Suspended {
			return errors.New("the database changed while the backup was loading, nothing was written")
		}
		current, err := rt.refuseMaskedTable(ctx, reviewed.Name, family, gone)
		if err != nil {
			return err
		}
		if current != rules {
			return errors.New("the masking rules changed while the backup was loading, nothing was written")
		}
		return nil
	}
}

// tableRestoreAudit captures the caller now, because the run ends after the request is gone.
func (rt *Router) tableRestoreAudit(r *http.Request, row tableRestoreResource) store.AuditEntry {
	a := rt.accessActor(r)
	return store.AuditEntry{
		ActorType: a.kind, ActorID: a.id, ActorName: a.name, Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path,
		RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: AuditActionTableRestore,
		Detail: tableRestoreAuditDetail(row),
	}
}

func tableRestoreAuditDetail(row tableRestoreResource) string {
	detail, _ := json.Marshal(struct {
		Database string `json:"database"`
		Backup   string `json:"backup"`
		Table    string `json:"table"`
		NewTable string `json:"new_table"`
		Rows     *int64 `json:"rows,omitempty"`
	}{row.DatabaseName, row.BackupID, row.Schema + "." + row.Table, row.Schema + "." + row.NewTable, row.Rows})
	return string(detail)
}

func (rt *Router) saveTableRestoreAudit(entry store.AuditEntry, status int) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: restore table audit id failed", slog.String("error", err.Error()))
		return
	}
	entry.ID, entry.StatusCode, entry.CreatedAt = id, status, store.FormatAuditTime(time.Now())
	ctx, cancel := store.AuditSaveContext(context.Background())
	defer cancel()
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: restore table audit save failed", slog.String("error", err.Error()))
	}
}

// handleListTableRestores lists the table restores of one database since the control plane started, newest first.
func (rt *Router) handleListTableRestores(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.loadDatabaseForRunner(w, r, r.PathValue("name"), "api: list table restores: load database failed")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, rt.tableRestores.list(db))
}

func randomTableRestoreID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate table restore id: %w", err)
	}
	return dbsessions.TableRestorePrefix + base64.RawURLEncoding.EncodeToString(buf), nil
}
