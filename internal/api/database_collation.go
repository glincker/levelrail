package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbcollation"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// AuditActionCollationRebuild marks a rebuild of indexes whose sorting rules changed, at its start and its end.
	AuditActionCollationRebuild = "database.collation.rebuild"

	collationBodyLimit = 8 << 10
	// collationIncomplete is a finished run that left something for a person.
	collationIncomplete = "incomplete"
	collationCanceled   = "canceled"
	// collationRecheckShare derives how often a pass looks for new containers and databases without a result.
	collationRecheckShare = 24
)

type collationIndex struct {
	Database   string `json:"database"`
	Schema     string `json:"schema"`
	Table      string `json:"table"`
	Index      string `json:"index"`
	Columns    string `json:"columns,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	Bytes      int64  `json:"bytes"`
	Unique     bool   `json:"unique"`
	// Blocking indexes stop reads and writes of their table while they are rebuilt.
	Blocking bool `json:"blocking"`
	// Leftover is set on an unusable index that is an unfinished copy of a working one.
	Leftover bool `json:"leftover,omitempty"`
}

type collationDatabase struct {
	Name     string `json:"name"`
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	Recorded string `json:"recorded,omitempty"`
	Actual   string `json:"actual,omitempty"`
	Indexes  int    `json:"indexes"`
	Bytes    int64  `json:"bytes"`
	// TextPartitions are tables split by ranges of text, whose rows are checked by the rebuild.
	TextPartitions int                     `json:"text_partitions"`
	Extensions     []dbcollation.Extension `json:"extensions"`
}

type collationResource struct {
	Database  string `json:"database"`
	State     string `json:"state"`
	Summary   string `json:"summary"`
	Library   string `json:"library,omitempty"`
	Major     int    `json:"major"`
	Indexes   int    `json:"indexes"`
	Bytes     int64  `json:"bytes"`
	Blocking  int    `json:"blocking"`
	Leftovers int    `json:"leftovers"`
	FreeBytes int64  `json:"free_bytes"`
	NeedBytes int64  `json:"need_bytes"`
	// ReadCopies follow this server and get the rebuilt indexes from it.
	ReadCopies  int                 `json:"read_copies"`
	Databases   []collationDatabase `json:"databases"`
	Rebuild     []collationIndex    `json:"rebuild"`
	Unusable    []collationIndex    `json:"unusable"`
	Truncated   bool                `json:"truncated"`
	CanRebuild  bool                `json:"can_rebuild"`
	RefusedCode string              `json:"refused_code,omitempty"`
	Refused     string              `json:"refused,omitempty"`
	PlanHash    string              `json:"plan_hash"`
	MayAct      bool                `json:"may_act"`
	CheckedAt   string              `json:"checked_at"`
	Run         *collationRun       `json:"run,omitempty"`
}

type collationRun struct {
	ID         string `json:"id"`
	Database   string `json:"database_name"`
	Status     string `json:"status"`
	Summary    string `json:"summary"`
	Error      string `json:"error,omitempty"`
	Stopping   bool   `json:"stopping"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	dbcollation.Progress

	instance string
	stop     chan struct{}
}

type collationRunResponse struct {
	Run *collationRun `json:"run"`
}

type collationRebuildRequest struct {
	PlanHash string `json:"plan_hash"`
	// Confirm must equal the database name.
	Confirm string `json:"confirm"`
	// AllowBlocking also rebuilds exclusion constraints, which blocks reads and writes of their table meanwhile.
	AllowBlocking bool `json:"allow_blocking,omitempty"`
	// RemoveLeftovers drops the unfinished index copies the plan lists.
	RemoveLeftovers bool `json:"remove_leftovers,omitempty"`
}

type collationStopRequest struct {
	RunID string `json:"run_id"`
}

type collationCheck struct {
	instance, version, container, state, summary string
	unusable                                     int
	at                                           time.Time
}

// collationState holds this process's runs and the last checks. A restart ends a run: the next check finds
// what is left, because a version is only accepted after the last index.
type collationState struct {
	mu   sync.Mutex
	runs map[string]*collationRun
	// rebuilt lets a stopped run go on where it was. It counts for one container only.
	rebuilt map[string]collationRebuilt
	checks  map[string]collationCheck
	// tried is when a pass last read a database, also when that failed, so every database gets its turn.
	tried    map[string]time.Time
	passing  bool
	lastPass time.Time
}

type collationRebuilt struct {
	container string
	keys      map[string]bool
}

func (c *collationState) run(d *store.DesiredDatabase) *collationRun {
	// ref: 782eccc03611
	c.mu.Lock()
	defer c.mu.Unlock()
	run := c.runs[d.Name]
	if run == nil || run.instance != d.InstanceID {
		return nil
	}
	out := *run
	return &out
}

func (c *collationState) update(name, id string, change func(*collationRun)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if run := c.runs[name]; run != nil && run.ID == id {
		change(run)
	}
}

func (c *collationState) done(name, container string) map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]bool{}
	if r := c.rebuilt[name]; r.container == container {
		for k := range r.keys {
			out[k] = true
		}
	}
	return out
}

func (c *collationState) markRebuilt(name, container, key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rebuilt == nil {
		c.rebuilt = map[string]collationRebuilt{}
	}
	r := c.rebuilt[name]
	if r.container != container {
		r = collationRebuilt{container: container, keys: map[string]bool{}}
		c.rebuilt[name] = r
	}
	r.keys[key] = true
}

func (c *collationState) saveCheck(d *store.DesiredDatabase, container string, res collationResource) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.checks == nil {
		c.checks = map[string]collationCheck{}
	}
	c.checks[d.Name] = collationCheck{instance: d.InstanceID, version: d.Version, container: container,
		state: res.State, summary: res.Summary, unusable: len(res.Unusable), at: time.Now()}
}

// due says whether a pass reads d now. A result of another container is dropped: its image may differ.
func (c *collationState) due(d store.DesiredDatabase, container string, every time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	ck, ok := c.checks[d.Name]
	if ok && ck.instance == d.InstanceID && ck.version == d.Version && ck.container == container && time.Since(ck.at) < every {
		return false
	}
	if ok && ck.container != container {
		delete(c.checks, d.Name)
	}
	if c.tried == nil {
		c.tried = map[string]time.Time{}
	}
	c.tried[d.Name] = time.Now()
	return true
}

func (c *collationState) check(d store.DesiredDatabase) (collationCheck, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ck, ok := c.checks[d.Name]
	return ck, ok && ck.instance == d.InstanceID && ck.version == d.Version
}

type collationTarget struct {
	db        *store.DesiredDatabase
	runtime   docker.Runtime
	container string
	server    dbcollation.Server
	set       runtimesettings.DBCollationSettings
}

func (rt *Router) collationTarget(w http.ResponseWriter, r *http.Request) (collationTarget, bool) {
	var none collationTarget
	d, ok := rt.dbAccessDatabase(w, r)
	if !ok {
		return none, false
	}
	if d.Engine != store.EnginePostgres {
		writeError(w, http.StatusBadRequest, "the text index check is available for postgres databases")
		return none, false
	}
	if rt.execRuntime == nil {
		writeError(w, http.StatusNotImplemented, "exec is not configured on this control plane")
		return none, false
	}
	runtime, state, ok := rt.resolveDatabaseExecContainer(w, r, d.Name, d.NodeID)
	if !ok {
		return none, false
	}
	set := rt.unsavedSettings().DBCollation(r.Context())
	server, err := dbcollation.Open(r.Context(), runtime, state.ID, set.ReadLimit)
	if err != nil {
		rt.collationUnreadable(w, d.Name, err)
		return none, false
	}
	return collationTarget{db: d, runtime: runtime, container: state.ID, server: server, set: set}, true
}

func (rt *Router) collationUnreadable(w http.ResponseWriter, name string, err error) {
	rt.logger.Warn("api: database index check failed", slog.String("name", name), slog.String("error", err.Error()))
	writeError(w, http.StatusBadGateway, "the database could not be read, check that it is running and try again")
}

// checkCollation reads the server and builds the answer. The report is what a rebuild works through.
func (rt *Router) checkCollation(ctx context.Context, t collationTarget) (dbcollation.Report, collationResource, error) {
	rep, err := dbcollation.Check(ctx, t.server, rt.collation.done(t.db.Name, t.container))
	if err != nil {
		return rep, collationResource{}, err
	}
	res := collationAnswer(t, rep)
	rt.collation.saveCheck(t.db, t.container, res)
	return rep, res, nil
}

func collationAnswer(t collationTarget, rep dbcollation.Report) collationResource {
	d := t.db
	count, bytes, largest := rep.Totals()
	res := collationResource{
		Database: d.Name, State: rep.State(), Library: rep.Library, Major: rep.Major, Indexes: count, Bytes: bytes,
		FreeBytes: rep.FreeBytes, ReadCopies: rep.Standbys, Databases: []collationDatabase{}, Rebuild: []collationIndex{}, Unusable: []collationIndex{},
		PlanHash:  rep.Hash(d.Name, d.InstanceID, d.Version, d.NodeID, t.container),
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if count > 0 {
		res.NeedBytes = dbcollation.NeedBytes(largest, t.set.DiskPercent, t.set.MinFreeBytes)
	}
	for _, x := range rep.Databases {
		row := collationDatabase{Name: x.Name, State: x.State, Reason: x.Reason, Recorded: x.Recorded, Actual: x.Actual,
			Indexes: len(x.Indexes), TextPartitions: len(x.Partitions), Extensions: append([]dbcollation.Extension{}, x.Extensions...)}
		for _, i := range x.Indexes {
			row.Bytes += i.Bytes
			if i.Exclusion {
				res.Blocking++
			}
			res.Rebuild = append(res.Rebuild, collationIndex{Database: x.Name, Schema: i.Schema, Table: i.Table, Index: i.Name, Columns: i.Columns,
				Constraint: i.Constraint, Bytes: i.Bytes, Unique: i.Unique, Blocking: i.Exclusion})
		}
		for _, i := range x.Invalid {
			if i.Leftover {
				res.Leftovers++
			}
			res.Unusable = append(res.Unusable, collationIndex{Database: x.Name, Schema: i.Schema, Table: i.Table, Index: i.Name, Leftover: i.Leftover})
		}
		res.Databases = append(res.Databases, row)
	}
	// The hash covers every index, the list is cut to the setting with the largest first.
	slices.SortStableFunc(res.Rebuild, func(a, b collationIndex) int { return cmp.Compare(b.Bytes, a.Bytes) })
	if len(res.Rebuild) > t.set.MaxListed {
		res.Rebuild, res.Truncated = res.Rebuild[:t.set.MaxListed], true
	}
	if len(res.Unusable) > t.set.MaxListed {
		res.Unusable, res.Truncated = res.Unusable[:t.set.MaxListed], true
	}
	res.Summary = collationSummary(d.Name, res)
	res.RefusedCode, res.Refused = collationRefusal(rep, res)
	res.CanRebuild = res.Refused == ""
	return res
}

func collationSummary(name string, res collationResource) string {
	again := fmt.Sprintf("Rebuild %d text indexes, about %s, the database stays online.", res.Indexes, humanBytes(res.Bytes))
	if res.Indexes == 0 {
		again = "No index is affected, only the new version has to be recorded."
	}
	switch res.State {
	case dbcollation.StateChanged:
		return name + " was created with another system library, so its text indexes may be out of order. " + again
	case dbcollation.StateUnknown:
		return "It cannot be told whether the text indexes of " + name + " match the system library of its image, because not every version is known. " + again
	}
	return "The text indexes of " + name + " match the system library of its image."
}

func collationRefusal(rep dbcollation.Report, res collationResource) (code, message string) {
	fixable := slices.ContainsFunc(rep.Databases, func(d dbcollation.Database) bool {
		return d.State == dbcollation.StateChanged || d.State == dbcollation.StateUnknown
	})
	switch {
	case rep.Major < dbcollation.MinMajor:
		return "too_old", fmt.Sprintf("Postgres %d cannot rebuild an index while the database is in use, upgrade it first", rep.Major)
	case rep.DamagesOnline():
		return "patch_first", fmt.Sprintf("Postgres %d.%d can damage an index that is rebuilt while the database is in use: upgrade the patch version first, to 14.4 or newer", rep.Major, rep.Patch)
	case rep.Replica:
		return "replica", "this server is a read copy: rebuild on the primary, its copies follow"
	case rep.Rebuilding:
		return "rebuilding", "a rebuild is still working in the database, wait for it to finish"
	case rep.Copying:
		return "copying", "a backup or copy is reading this database, wait for it to finish"
	case !fixable && res.Leftovers == 0:
		return "nothing_to_do", "there is nothing to rebuild"
	case res.FreeBytes < res.NeedBytes:
		return "disk", fmt.Sprintf("the largest index needs %s of free disk space and %s is free", humanBytes(res.NeedBytes), humanBytes(res.FreeBytes))
	}
	return "", ""
}

// handleGetDatabaseCollation reads a Postgres server and answers which text indexes no longer match its
// system library, with the plan of a rebuild. It changes nothing.
func (rt *Router) handleGetDatabaseCollation(w http.ResponseWriter, r *http.Request) {
	t, ok := rt.collationTarget(w, r)
	if !ok {
		return
	}
	_, res, err := rt.checkCollation(r.Context(), t)
	if err != nil {
		rt.collationUnreadable(w, t.db.Name, err)
		return
	}
	if res.Run = rt.collation.run(t.db); res.Run != nil && res.Run.Status == store.BackupStatusRunning {
		res.CanRebuild, res.RefusedCode, res.Refused = false, "rebuilding", "a rebuild is running"
	}
	_, _, abilities, err := rt.resolveCaller(r.Context(), r)
	res.MayAct = err == nil && hasAbility(abilities, AbilityRoot) && rt.mayActOnSessions(r)
	writeJSON(w, http.StatusOK, res)
}

// handleGetDatabaseCollationRun answers the last rebuild of this database since the control plane started.
func (rt *Router) handleGetDatabaseCollationRun(w http.ResponseWriter, r *http.Request) {
	d, ok := rt.dbAccessDatabase(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, collationRunResponse{Run: rt.collation.run(d)})
}

func (rt *Router) refuseAgentCollation(w http.ResponseWriter, r *http.Request) bool {
	rec, err := rt.callerTokenRecord(r)
	if err != nil {
		rt.internalError(w, "api: rebuild indexes: resolve caller", err)
		return true
	}
	if agentNameFrom(r.Context()) != "" || rt.callerIsAgent(r) || isAgentToken(rec) {
		writeError(w, http.StatusForbidden, "rebuilding indexes is not available to agent tokens, a person must do it")
		return true
	}
	return false
}

func (rt *Router) collationProtected(ctx context.Context, name string) (bool, error) {
	env, err := rt.environmentForResource(ctx, resourcePrefixDatabase, name)
	if err != nil {
		return false, fmt.Errorf("check the environment of the database: %w", err)
	}
	return env != nil && env.Protected, nil
}

// refuseCollationBusy answers while other work reads or rewrites the database. The caller holds the database.
func (rt *Router) refuseCollationBusy(w http.ResponseWriter, r *http.Request, d *store.DesiredDatabase) bool {
	if rt.majorUpgrades != nil && rt.refuseWhileMinorUpgrade(w, r, d.Name) {
		return true
	}
	if err := rt.checkNoRestoreInFlight(r.Context(), d.Name); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return true
	}
	if rt.dataImports != nil {
		row, found, err := rt.dataImports.GetDatabaseDataImport(r.Context(), d.Name)
		if err != nil {
			rt.internalError(w, "api: rebuild indexes: read data import", err, slog.String("name", d.Name))
			return true
		}
		if found && row.Status == store.DataImportCopying {
			writeError(w, http.StatusConflict, "data is being copied into this database: wait for it to finish")
			return true
		}
	}
	// Later backups see the busy mark, so only one that already runs has to be ruled out.
	release, ok := rt.claimDatabaseBackup(w, r, d)
	if ok {
		release()
	}
	return !ok
}

// handleRebuildDatabaseCollation starts the reviewed rebuild of the text indexes of one Postgres server.
// It works on the live database, so it needs root, the plan the person saw and the database name.
func (rt *Router) handleRebuildDatabaseCollation(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[collationRebuildRequest](w, r, collationBodyLimit, decodeStrict())
	if !ok {
		return
	}
	name := r.PathValue("name")
	if req.Confirm != name || req.PlanHash == "" {
		writeError(w, http.StatusBadRequest, "plan_hash from the check and confirm with the database name are required")
		return
	}
	if rt.refuseAgentCollation(w, r) || rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	protected, err := rt.collationProtected(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: rebuild indexes failed", err, slog.String("name", name))
		return
	}
	if protected {
		writeCodedError(w, http.StatusConflict, "protected_environment", "this database is in a protected environment, take the protection off before you rebuild its indexes")
		return
	}
	t, ok := rt.collationTarget(w, r)
	if !ok {
		return
	}
	// Held to the end of the run, so no backup, restore, upgrade, stop or sleep starts in between.
	release, ok := rt.holdDatabase(w, r, name)
	if !ok {
		return
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()
	if rt.refuseCollationBusy(w, r, t.db) {
		return
	}
	rep, res, err := rt.checkCollation(r.Context(), t)
	if err != nil {
		rt.collationUnreadable(w, name, err)
		return
	}
	if res.PlanHash != req.PlanHash {
		writeCodedError(w, http.StatusConflict, "plan_changed", "the indexes changed since you reviewed them, review the plan again")
		return
	}
	if res.Refused != "" {
		status := http.StatusConflict
		if res.RefusedCode == "disk" {
			status = http.StatusInsufficientStorage
		}
		writeCodedError(w, status, res.RefusedCode, res.Refused)
		return
	}
	run := collationRun{ID: "idx_" + rand.Text(), Database: name, Status: store.BackupStatusRunning, StartedAt: time.Now().UTC().Format(time.RFC3339),
		Progress: dbcollation.Progress{Total: res.Indexes, TotalBytes: res.Bytes, Accepted: []string{}, Problems: []dbcollation.Problem{}},
		instance: t.db.InstanceID, stop: make(chan struct{})}
	run.Summary = collationRunSummary(run)
	answer, stored := run, run
	rt.collation.mu.Lock()
	if rt.collation.runs == nil {
		rt.collation.runs = map[string]*collationRun{}
	}
	rt.collation.runs[name] = &stored
	rt.collation.mu.Unlock()

	entry := rt.collationAudit(r)
	entry.Detail = collationAuditDetail(run)
	rt.saveTableRestoreAudit(entry, http.StatusAccepted)
	allowed := rt.collationStillAllowed(r, t)
	started = true
	go func() {
		defer release()
		rt.runCollation(context.WithoutCancel(r.Context()), t, rep, run, req, allowed, entry)
	}()
	writeJSON(w, http.StatusAccepted, answer)
}

func (rt *Router) runCollation(ctx context.Context, t collationTarget, rep dbcollation.Report, run collationRun, req collationRebuildRequest, allowed func(context.Context) error, entry store.AuditEntry) {
	name := t.db.Name
	progress, err := dbcollation.Rebuild(ctx, t.server, rep, dbcollation.Options{
		RunID: run.ID, AllowBlocking: req.AllowBlocking, RemoveLeftovers: req.RemoveLeftovers,
		LockWait: t.set.LockWait, IndexTimeout: t.set.IndexTimeout, CountTimeout: t.set.ReadLimit,
		DiskPercent: t.set.DiskPercent, MinFreeBytes: t.set.MinFreeBytes, Recheck: allowed, Stop: run.stop,
		Rebuilt: func(key string) { rt.collation.markRebuilt(name, t.container, key) },
		Report: func(p dbcollation.Progress) {
			rt.collation.update(name, run.ID, func(c *collationRun) {
				c.Progress = p
				c.Summary = collationRunSummary(*c)
			})
		},
	})
	// Read again first, so the page never shows a finished run next to the old verdict.
	if _, _, cerr := rt.checkCollation(ctx, t); cerr != nil {
		rt.logger.Warn("api: check after index rebuild failed", slog.String("name", name), slog.String("error", cerr.Error()))
	}
	run.Progress, run.Status = progress, store.BackupStatusSucceeded
	status := http.StatusOK
	switch {
	case errors.Is(err, dbcollation.ErrStopped):
		run.Status = collationCanceled
	case err != nil:
		run.Status, run.Error, status = store.BackupStatusFailed, collationRunError(err), http.StatusInternalServerError
		rt.logger.Error("api: index rebuild failed", slog.String("name", name), slog.String("run", run.ID), slog.String("error", err.Error()))
	case len(progress.Problems) > 0:
		run.Status = collationIncomplete
	}
	run.Summary, run.FinishedAt = collationRunSummary(run), time.Now().UTC().Format(time.RFC3339)
	entry.Detail = collationAuditDetail(run)
	rt.saveTableRestoreAudit(entry, status)
	rt.collation.update(name, run.ID, func(c *collationRun) { *c = run })
}

// collationHalt is a reason to end a run that is safe to show.
type collationHalt string

func (e collationHalt) Error() string { return string(e) }

func collationRunError(err error) string {
	var halt collationHalt
	if errors.As(err, &halt) {
		return halt.Error()
	}
	return "the connection to the database was lost. Run the check again to see what is left"
}

// collationStillAllowed reads the caller, the locks and the database again before every change, since a run
// outlives its request by hours.
func (rt *Router) collationStillAllowed(r *http.Request, t collationTarget) func(context.Context) error {
	probe := r.Clone(context.WithoutCancel(r.Context()))
	d := *t.db
	return func(ctx context.Context) error {
		fresh := authMemoBypass(withoutProjectAccessMemo(ctx))
		probe := probe.WithContext(fresh)
		_, _, abilities, err := rt.resolveCaller(fresh, probe)
		if err != nil || !hasAbility(abilities, AbilityRoot) || !rt.stillAuthorizedForDatabase(fresh, probe, dbauthz.ActionWrite, dbauthz.ResourcePrefix+d.Name) {
			return collationHalt("the person who started this may no longer do it, so nothing more is rebuilt")
		}
		if rt.emergencyLockedNow(ctx) {
			return collationHalt("an emergency lock is on, so nothing more is rebuilt")
		}
		if protected, err := rt.collationProtected(ctx, d.Name); err != nil || protected {
			return collationHalt("the database is in a protected environment, so nothing more is rebuilt")
		}
		now, err := rt.databases.GetDesiredDatabase(ctx, d.Name)
		if err != nil || now.InstanceID != d.InstanceID || now.NodeID != d.NodeID || now.Version != d.Version || now.Suspended {
			return collationHalt("the database was changed, moved or stopped, so nothing more is rebuilt")
		}
		state, err := t.runtime.InspectByName(ctx, databaseContainerName(d.Name))
		if err != nil || state == nil || !state.Running || state.ID != t.container {
			return collationHalt("the database restarted in another container, run the check again")
		}
		return nil
	}
}

// handleStopDatabaseCollation stops a running rebuild. The index in work is cancelled and its unfinished
// copy removed, finished indexes stay.
func (rt *Router) handleStopDatabaseCollation(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[collationStopRequest](w, r, collationBodyLimit, decodeStrict())
	if !ok {
		return
	}
	if rt.refuseAgentCollation(w, r) {
		return
	}
	d, ok := rt.dbAccessDatabase(w, r)
	if !ok {
		return
	}
	run := rt.collation.run(d)
	if run == nil || run.ID != req.RunID || run.Status != store.BackupStatusRunning {
		writeError(w, http.StatusConflict, "this rebuild is not running")
		return
	}
	rt.collation.update(d.Name, run.ID, func(c *collationRun) {
		if !c.Stopping {
			c.Stopping = true
			close(c.stop)
		}
	})
	writeJSON(w, http.StatusAccepted, rt.collation.run(d))
}

func collationRunSummary(run collationRun) string {
	duplicates := 0
	for _, p := range run.Problems {
		if p.Kind == dbcollation.ProblemDuplicates {
			duplicates++
		}
	}
	text := fmt.Sprintf("%d of %d indexes rebuilt, %d with duplicates", run.Done, run.Total, duplicates)
	if other := len(run.Problems) - duplicates; other > 0 {
		text += fmt.Sprintf(", %d other problems", other)
	}
	return text
}

// collationAudit captures the caller now, because the run ends after the request is gone.
func (rt *Router) collationAudit(r *http.Request) store.AuditEntry {
	a := rt.accessActor(r)
	return store.AuditEntry{
		ActorType: a.kind, ActorID: a.id, ActorName: a.name, Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path,
		RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")), Action: AuditActionCollationRebuild,
	}
}

func collationAuditDetail(run collationRun) string {
	detail, _ := json.Marshal(struct {
		Database string   `json:"database"`
		Run      string   `json:"run"`
		Status   string   `json:"status"`
		Total    int      `json:"total"`
		Done     int      `json:"done"`
		Problems int      `json:"problems"`
		Accepted []string `json:"accepted"`
	}{run.Database, run.ID, run.Status, run.Total, run.Done, len(run.Problems), run.Accepted})
	return string(detail)
}

// refuseDatabaseBusy refuses a version change while a rebuild, restore or import holds the database.
func refuseDatabaseBusy(w http.ResponseWriter, name string) bool {
	if backup.CheckNoImport(backup.DatabaseBusyKey(name)) != nil {
		writeError(w, http.StatusConflict, "another job works on this database (a restore, import or index rebuild), wait for it to finish")
		return true
	}
	return false
}

// kickCollationPass starts one background pass over all Postgres databases when the last one is old enough.
func (rt *Router) kickCollationPass(ctx context.Context, dbs []store.DesiredDatabase) {
	every := rt.unsavedSettings().DBCollation(ctx).CheckEvery
	if every <= 0 || rt.execRuntime == nil {
		return
	}
	rt.collation.mu.Lock()
	defer rt.collation.mu.Unlock()
	if rt.collation.passing || time.Since(rt.collation.lastPass) < every/collationRecheckShare {
		return
	}
	rt.collation.passing = true
	go rt.collationPass(context.WithoutCancel(ctx), dbs)
}

// collationPass reads the databases whose result is old, missing or of another container, longest waiting first.
// It only fills the cache, every reader filters by its own caller's access.
func (rt *Router) collationPass(ctx context.Context, dbs []store.DesiredDatabase) {
	defer func() {
		rt.collation.mu.Lock()
		rt.collation.passing, rt.collation.lastPass = false, time.Now()
		rt.collation.mu.Unlock()
	}()
	rt.collationPassWith(ctx, dbs, rt.unsavedSettings().DBCollation(ctx))
}

func (rt *Router) collationPassWith(ctx context.Context, dbs []store.DesiredDatabase, set runtimesettings.DBCollationSettings) {
	list := slices.DeleteFunc(slices.Clone(dbs), func(d store.DesiredDatabase) bool {
		return d.Engine != store.EnginePostgres || d.Suspended
	})
	rt.collation.mu.Lock()
	tried := maps.Clone(rt.collation.tried)
	rt.collation.mu.Unlock()
	slices.SortStableFunc(list, func(a, b store.DesiredDatabase) int { return tried[a.Name].Compare(tried[b.Name]) })
	read := 0
	for _, d := range list {
		if read == set.PerPass {
			return
		}
		did, err := rt.collationPassOne(ctx, d, set)
		if did {
			read++
		}
		if err != nil {
			rt.logger.Debug("api: background index check skipped a database", slog.String("name", d.Name), slog.String("error", err.Error()))
		}
	}
}

// collationPassOne says whether it read the database.
func (rt *Router) collationPassOne(ctx context.Context, d store.DesiredDatabase, set runtimesettings.DBCollationSettings) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, set.ReadLimit)
	defer cancel()
	runtime, err := rt.execRuntime(d.NodeID)
	if err != nil {
		return false, fmt.Errorf("reach the node: %w", err)
	}
	state, err := runtime.InspectByName(ctx, databaseContainerName(d.Name))
	if err != nil {
		return false, fmt.Errorf("inspect the container: %w", err)
	}
	if state == nil || !state.Running || !rt.collation.due(d, state.ID, set.CheckEvery) {
		return false, nil
	}
	server, err := dbcollation.Open(ctx, runtime, state.ID, set.ReadLimit)
	if err != nil {
		return true, err
	}
	_, _, err = rt.checkCollation(ctx, collationTarget{db: &d, runtime: runtime, container: state.ID, server: server, set: set})
	return true, err
}

// collationAttentionItems raises one item per visible database whose text indexes no longer match its image
// or that holds an unfinished index. It reads the cache only and names no table.
func (rt *Router) collationAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list databases failed", slog.String("error", err.Error()))
		return nil
	}
	rt.kickCollationPass(r.Context(), dbs)
	var items []attention.Item
	for _, d := range dbs {
		ck, ok := rt.collation.check(d)
		if !ok || !canSee(d.Name) {
			continue
		}
		detail := ck.summary
		if ck.state != dbcollation.StateChanged {
			if ck.unusable == 0 {
				continue
			}
			detail = fmt.Sprintf("%d indexes are not used by Postgres, because building them did not finish", ck.unusable)
		}
		it := feedItem(attention.Warning, attention.KindDatabaseCollation, d.Name, detail, map[string]string{"database": d.Name})
		it.Link = "/databases/" + d.Name + "/extensions"
		items = append(items, it)
	}
	return items
}
