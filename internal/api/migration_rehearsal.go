package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/datamigrate"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/dbschema"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secretmask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// A rehearsal runs an app's migration command from a chosen image against a temporary copy of
// its database. It needs what a debug copy needs (root and the exec setting) plus what copying
// the database needs, and its container sits on a network that holds only the copy.

const (
	envMigrationRehearsalKeep     = "APP_MIGRATION_REHEARSAL_KEEP"
	defaultMigrationRehearsalKeep = 20

	rehearsalBranchPrefix = "rehearsal-"
	rehearsalIDPrefix     = "reh"

	auditActionRehearsalStart  = "app.migration_rehearsal.start"
	auditActionRehearsalFinish = "app.migration_rehearsal.finish"

	rehearsalSourceRequest = "request"
	rehearsalSourceRelease = "release_process"
	rehearsalSourceHook    = "pre_deploy_hook"
	rehearsalSourcePreview = "preview_policy"
)

type migrationRehearsalStore interface {
	CreateMigrationRehearsal(ctx context.Context, m store.MigrationRehearsal, keep int) error
	UpdateMigrationRehearsal(ctx context.Context, m store.MigrationRehearsal) error
	GetMigrationRehearsal(ctx context.Context, app, id string) (store.MigrationRehearsal, error)
	ListMigrationRehearsals(ctx context.Context, app string) ([]store.MigrationRehearsal, error)
	ListUnfinishedMigrationRehearsals(ctx context.Context) ([]store.MigrationRehearsal, error)
	CheckAppImage(ctx context.Context, app, image string) error
}

type migrationRehearsalRequest struct {
	// Image or DeployID picks the version; neither uses the app's current image.
	Image    string `json:"image,omitempty"`
	DeployID string `json:"deploy_id,omitempty"`
	// Database is only needed when the app is linked to more than one database.
	Database string `json:"database,omitempty"`
	// Command replaces the app's own migration command. It runs through sh.
	Command string `json:"command,omitempty"`
	// SkipEnv leaves variables out of the container, for ones that name a database this run may not use.
	SkipEnv        []string `json:"skip_env,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	// Source "backup" restores the newest backup instead of copying the live database.
	Source string `json:"source,omitempty"`
	// Boot, with source "backup", keeps the restored copy, migrates it and starts the release against it.
	Boot bool `json:"boot,omitempty"`
}

type migrationRehearsalResource struct {
	ID            string `json:"id"`
	App           string `json:"app"`
	Database      string `json:"database"`
	Image         string `json:"image"`
	Command       string `json:"command,omitempty"`
	CommandSource string `json:"command_source"`
	// CopyMode is full, or anonymized when the database has masking rules.
	CopyMode string `json:"copy_mode"`
	// Status is copying, running, passed, failed or error.
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	DurationMS int64  `json:"duration_ms"`
	Output     string `json:"output,omitempty"`
	// SchemaDiff is only set for PostgreSQL.
	SchemaDiff *dbschema.Result `json:"schema_diff,omitempty"`
	// DetailsHidden is true when the caller may not read the database the run used.
	DetailsHidden bool   `json:"details_hidden,omitempty"`
	CreatedAt     string `json:"created_at"`
	FinishedAt    string `json:"finished_at,omitempty"`
	// BackupID and BackupStartedAt are set for a run on a restored backup.
	BackupID        string `json:"backup_id,omitempty"`
	BackupStartedAt string `json:"backup_started_at,omitempty"`
	Health          string `json:"health,omitempty"`
}

type migrationRehearsalList struct {
	Rehearsals []migrationRehearsalResource `json:"rehearsals"`
	// Command is what a rehearsal runs by default, empty when the app has no migration command.
	Command       string   `json:"command,omitempty"`
	CommandSource string   `json:"command_source,omitempty"`
	Databases     []string `json:"databases"`
}

var rehearsalSlots = &oneShotGuard{active: map[string]int{}, cancels: map[string]context.CancelFunc{}}

func (rt *Router) rehearsalStore(w http.ResponseWriter) (migrationRehearsalStore, bool) {
	s, ok := rt.databases.(migrationRehearsalStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "migration rehearsals are not available on this control plane")
	}
	return s, ok
}

// handleCreateMigrationRehearsal copies the app's database and runs the migration command of an
// image against the copy. It answers at once; the result is read from the rehearsal.
func (rt *Router) handleCreateMigrationRehearsal(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.rehearsalStore(w)
	if !ok {
		return
	}
	svc, builder, runtime, ok := rt.debugCopyTarget(w, r)
	if !ok {
		return
	}
	var req migrationRehearsalRequest
	if !decodeReq(w, r, &req) {
		return
	}
	switch req.Source {
	case "":
		if req.Boot {
			writeError(w, http.StatusBadRequest, `boot needs source "backup"`)
			return
		}
	case rehearsalFromBackup:
		if req.Boot {
			rt.startBootRehearsal(w, r, rs, builder, runtime, svc, req)
			return
		}
		// The restore runs with no network at all, so it needs none of the isolation checks below.
		rt.startBackupRehearsal(w, r, svc, req)
		return
	default:
		writeError(w, http.StatusBadRequest, `source must be empty or "backup"`)
		return
	}
	isolator, ok := runtime.(rehearsalIsolator)
	if !ok {
		writeError(w, http.StatusNotImplemented, "this container runtime cannot isolate a rehearsal from the live database, so none is started")
		return
	}
	// Checked before the database is copied, which can take long.
	if err := isolator.CheckHostIsolation(r.Context()); err != nil {
		if errors.Is(err, docker.ErrHostIsolationUnsupported) {
			writeError(w, http.StatusNotImplemented, "a rehearsal needs Docker Engine 28 or later: this container engine cannot keep the migration from reaching the server itself, so none is started")
			return
		}
		rt.logger.Error("api: migration rehearsal: check engine failed", slog.String("error", err.Error()), slog.String("name", svc.Name))
		writeError(w, http.StatusBadGateway, "the version of the container engine could not be read, so no rehearsal is started")
		return
	}
	if req.TimeoutSeconds < 0 || req.TimeoutSeconds > maxPreviewMigrateSeconds {
		writeError(w, http.StatusBadRequest, "timeout_seconds must be between 0 and "+strconv.Itoa(maxPreviewMigrateSeconds)+" (0 uses the platform default)")
		return
	}
	command, source, ok := rt.rehearsalCommand(w, r, svc, req.Command)
	if !ok {
		return
	}
	database, ok := rt.rehearsalDatabase(w, r, svc, req.Database)
	if !ok {
		return
	}
	version, ok := rt.rehearsalVersion(w, r, rs, runtime, svc, req)
	if !ok {
		return
	}

	release, ok := rehearsalSlots.acquire(svc.Name, 1)
	if !ok {
		writeError(w, http.StatusConflict, "a rehearsal of app "+svc.Name+" is already running")
		return
	}
	started := false
	defer func() {
		if !started {
			release()
		}
	}()

	copyID, err := newDebugCopyID()
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: generate id failed", err)
		return
	}
	suffix := strings.TrimPrefix(copyID, "dbg")
	timeout := rt.previewMigratePlatformTimeout(r.Context())
	if req.TimeoutSeconds > 0 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	branch, ok := rt.startRehearsalBranch(w, r, database, rehearsalBranchPrefix+suffix, timeout)
	if !ok {
		return
	}
	row := store.MigrationRehearsal{
		ID: rehearsalIDPrefix + suffix, AppName: svc.Name, DatabaseName: database, BranchName: branch.DatabaseName, CopyMode: branch.Mode,
		Image: version.Image, Command: secretmask.Mask(datamigrate.Redact(command.text)), CommandSource: source, Status: store.MigrationRehearsalCopying,
		CreatedBy: rt.accessActor(r).id, CreatedAt: store.MigrationRehearsalTime(time.Now()),
	}
	if err := rs.CreateMigrationRehearsal(r.Context(), row, envInt(envMigrationRehearsalKeep, defaultMigrationRehearsalKeep)); err != nil {
		// The copy is still being filled, so its short lifetime removes it.
		rt.internalError(w, "api: migration rehearsal: save failed", err, slog.String("name", svc.Name))
		return
	}
	job := &rehearsalJob{
		rt: rt, store: rs, builder: builder, runtime: runtime, isolator: isolator, row: row, copyID: copyID,
		service: rehearsalService(version, database, branch.DatabaseName), argv: command.argv, skipEnv: req.SkipEnv, timeout: timeout,
	}
	job.total = rt.rehearsalTTL(r.Context(), timeout)
	rt.auditRehearsal(r.Context(), r, auditActionRehearsalStart, row)
	started = true
	go func() { //nolint:gosec // the request ends long before the copy and the migration do
		defer release()
		job.run(context.Background())
	}()
	writeJSON(w, http.StatusAccepted, toRehearsalResource(row, false))
}

// auditRehearsal leaves the command out: its text can hold a credential.
func (rt *Router) auditRehearsal(ctx context.Context, r *http.Request, action string, m store.MigrationRehearsal) {
	detail := map[string]any{"app": m.AppName, "rehearsal": m.ID, "database": m.DatabaseName, "branch": m.BranchName, "image": m.Image, "status": m.Status}
	if m.ExitCode != nil {
		detail["exit_code"] = *m.ExitCode
	}
	if r == nil {
		detail["started_by"] = m.CreatedBy
	}
	rt.auditBranch(ctx, r, action, detail)
}

type rehearsalArgv struct {
	argv []string
	text string
}

// rehearsalCommand is the requested command, else the one the app runs before a release takes traffic.
func (rt *Router) rehearsalCommand(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, requested string) (rehearsalArgv, string, bool) {
	if c := strings.TrimSpace(requested); c != "" {
		if len(c) > maxPreviewMigrateCommand {
			writeError(w, http.StatusBadRequest, "command must be at most "+strconv.Itoa(maxPreviewMigrateCommand)+" characters")
			return rehearsalArgv{}, "", false
		}
		return shellArgv(c), rehearsalSourceRequest, true
	}
	c, source, err := rt.appMigrationCommand(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: read command failed", err, slog.String("name", svc.Name))
		return rehearsalArgv{}, "", false
	}
	if source == "" {
		writeCodedError(w, http.StatusBadRequest, "migration_command_required", "this app has no release command, pre-deploy hook or preview migrate command; send the command to rehearse")
		return rehearsalArgv{}, "", false
	}
	return c, source, true
}

func shellArgv(c string) rehearsalArgv {
	return rehearsalArgv{argv: []string{"sh", "-c", c}, text: c}
}

func (rt *Router) appMigrationCommand(ctx context.Context, svc *store.DesiredService) (rehearsalArgv, string, error) {
	if ps, ok := rt.apps.(interface {
		GetServiceProcesses(ctx context.Context, service string) (map[string]appspec.Process, error)
	}); ok {
		procs, err := ps.GetServiceProcesses(ctx, svc.Name)
		if err != nil {
			return rehearsalArgv{}, "", err
		}
		if c := procs[appspec.ProcessRelease].Command; len(c) > 0 {
			return rehearsalArgv{argv: c, text: strings.Join(c, " ")}, rehearsalSourceRelease, nil
		}
	}
	if svc.Hooks != nil && strings.TrimSpace(svc.Hooks.PreDeploy) != "" {
		return shellArgv(svc.Hooks.PreDeploy), rehearsalSourceHook, nil
	}
	if rt.previewEnvironments != nil {
		s, err := rt.previewEnvironments.GetPreviewAppSettings(ctx, svc.Name)
		if err != nil {
			return rehearsalArgv{}, "", err
		}
		if s.MigrateCommand != "" {
			return shellArgv(s.MigrateCommand), rehearsalSourcePreview, nil
		}
	}
	return rehearsalArgv{}, "", nil
}

// rehearsalDatabases lists the linked managed databases a migration can run against.
func (rt *Router) rehearsalDatabases(ctx context.Context, svc *store.DesiredService) ([]string, error) {
	var out []string
	for _, ref := range databaseEnvRefs(svc) {
		if slices.Contains(out, ref.Database) {
			continue
		}
		d, err := rt.databases.GetDesiredDatabase(ctx, ref.Database)
		if errors.Is(err, store.ErrDatabaseNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if schemaBranchEngine(d.Engine) || d.Engine == store.EngineMongoDB {
			out = append(out, ref.Database)
		}
	}
	slices.Sort(out)
	return out, nil
}

// rehearsalDatabase picks the database to copy and checks the caller may copy it. The route saw only the app.
func (rt *Router) rehearsalDatabase(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, requested string) (string, bool) {
	linked, err := rt.rehearsalDatabases(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: list databases failed", err, slog.String("name", svc.Name))
		return "", false
	}
	name := requested
	switch {
	case len(linked) == 0:
		writeError(w, http.StatusConflict, "this app is not linked to a managed SQL or MongoDB database, so there is nothing to copy")
		return "", false
	case name == "" && len(linked) > 1:
		writeError(w, http.StatusBadRequest, "this app is linked to more than one database; send database with one of: "+strings.Join(rt.visibleDatabases(r, linked), ", "))
		return "", false
	case name == "":
		name = linked[0]
	case !slices.Contains(linked, name):
		writeError(w, http.StatusBadRequest, "database must be a managed SQL or MongoDB database linked to this app")
		return "", false
	}
	noteSecondDatabase(r, name)
	if !rt.authorizeRefs(w, r, AbilityRoot, notFoundAs(http.StatusForbidden, "this action needs admin on the database"), databaseRef(name)) {
		return "", false
	}
	if !rt.agentMayReachDatabase(r, AbilityRoot, name) {
		noteDenied(r)
		writeError(w, http.StatusNotFound, "database not found")
		return "", false
	}
	return name, rt.requireDBAction(w, r, dbauthz.ActionAdmin, name) && rt.requireReachableBranch(w, r, name)
}

func (rt *Router) visibleDatabases(r *http.Request, names []string) []string {
	canSee := rt.branchNameVisible(r)
	out := []string{}
	for _, n := range names {
		if canSee(n) {
			out = append(out, n)
		}
	}
	return out
}

// rehearsalVersion resolves the image and applies every gate a deploy of it would meet, because the
// container gets the app's variables.
func (rt *Router) rehearsalVersion(w http.ResponseWriter, r *http.Request, rs migrationRehearsalStore, runtime docker.Runtime, svc *store.DesiredService, req migrationRehearsalRequest) (store.DesiredService, bool) {
	version := *svc
	image := strings.TrimSpace(req.Image)
	switch {
	case image != "" && req.DeployID != "":
		writeError(w, http.StatusBadRequest, "send image or deploy_id, not both")
		return version, false
	case req.DeployID != "":
		if !rt.selectDebugDeploy(w, r, &version, req.DeployID) {
			return version, false
		}
	case image != "" && image != svc.Image:
		if err := validateImageReference(image); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return version, false
		}
		// A new image would run with the app's secrets before anyone approved it.
		if rt.refuseIfProtected(w, r, svc.Name) || rt.refuseIfProtectedEnvironment(w, r, svc.Name, "rehearse the running image, or a deploy that was already approved") {
			return version, false
		}
		version.Image, version.ImageID, version.ImageIDRef = image, "", ""
	}
	if version.Image == "" || appspec.IsPendingImage(version.Image) {
		writeError(w, http.StatusConflict, "this app has no built image yet")
		return version, false
	}
	if err := rs.CheckAppImage(r.Context(), svc.Name, version.Image); err != nil {
		if errors.Is(err, store.ErrDesiredImageRefused) {
			writeError(w, http.StatusForbidden, "this image is not allowed for this app")
			return version, false
		}
		rt.internalError(w, "api: migration rehearsal: check image failed", err, slog.String("name", svc.Name))
		return version, false
	}
	if _, ok := rt.policyGate(w, r, version, policyOverride{}); !ok {
		return version, false
	}
	return version, rt.checkDebugImage(w, r, runtime, &version, req.DeployID != "" && version.Image != svc.Image)
}

// startRehearsalBranch copies the database through the normal branch create, so its access checks, size
// limit, disk guard and quota all apply. A database with masking rules is only ever copied masked.
func (rt *Router) startRehearsalBranch(w http.ResponseWriter, r *http.Request, database, name string, timeout time.Duration) (store.DatabaseBranch, bool) {
	plan, err := rt.maskingPlanFor(r.Context(), database)
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: read masking rules failed", err, slog.String("name", database))
		return store.DatabaseBranch{}, false
	}
	mode := dbbranch.ModeFull
	if plan != nil {
		mode = dbbranch.ModeAnonymized
	}
	br := r.Clone(r.Context())
	br.SetPathValue("name", database)
	return rt.startLiveBranch(w, br, createBranchRequest{Name: name, Mode: mode, TTL: rt.rehearsalTTL(r.Context(), timeout).String()})
}

// rehearsalTTL outlives the run, so the expiry job only removes a copy a crash left behind.
func (rt *Router) rehearsalTTL(ctx context.Context, timeout time.Duration) time.Duration {
	ttl := 2 * (rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout) + timeout)
	return max(ttl, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBranchesMinTTL), time.Minute).Truncate(time.Second)
}

// handleListMigrationRehearsals lists an app's rehearsals, newest first, with the command and databases a new one can use.
func (rt *Router) handleListMigrationRehearsals(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.rehearsalStore(w)
	if !ok {
		return
	}
	svc, ok := rt.loadExecApp(w, r, r.PathValue("name"))
	if !ok {
		return
	}
	rows, err := rs.ListMigrationRehearsals(r.Context(), svc.Name)
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: list failed", err, slog.String("name", svc.Name))
		return
	}
	linked, err := rt.rehearsalDatabases(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: list databases failed", err, slog.String("name", svc.Name))
		return
	}
	command, source, err := rt.appMigrationCommand(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: read command failed", err, slog.String("name", svc.Name))
		return
	}
	out := migrationRehearsalList{Rehearsals: make([]migrationRehearsalResource, 0, len(rows)), Command: command.text, CommandSource: source, Databases: rt.visibleDatabases(r, linked)}
	hidden := rt.rehearsalDetailsHidden(r)
	for _, m := range rows {
		out.Rehearsals = append(out.Rehearsals, toRehearsalResource(m, hidden(m.DatabaseName)))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetMigrationRehearsal returns one rehearsal with its output and schema changes.
func (rt *Router) handleGetMigrationRehearsal(w http.ResponseWriter, r *http.Request) {
	rs, ok := rt.rehearsalStore(w)
	if !ok {
		return
	}
	m, err := rs.GetMigrationRehearsal(r.Context(), r.PathValue("name"), r.PathValue("id"))
	if errors.Is(err, store.ErrMigrationRehearsalNotFound) {
		writeError(w, http.StatusNotFound, "rehearsal not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: migration rehearsal: load failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toRehearsalResource(m, rt.rehearsalDetailsHidden(r)(m.DatabaseName)))
}

// rehearsalDetailsHidden is true for a database the caller may not read: migration output can quote rows.
func (rt *Router) rehearsalDetailsHidden(r *http.Request) func(string) bool {
	demo := r.Context().Value(demoCtxKey{}) != nil
	az, seen := rt.newBranchAuthz(r), map[string]bool{}
	return func(name string) bool {
		v, ok := seen[name]
		if !ok {
			allowed, hidden := az.verdict(dbauthz.ActionRead, name)
			v = demo || !allowed || hidden || !rt.agentMayReadDatabase(r, name)
			seen[name] = v
		}
		return v
	}
}

func toRehearsalResource(m store.MigrationRehearsal, hidden bool) migrationRehearsalResource {
	res := migrationRehearsalResource{
		ID: m.ID, App: m.AppName, Database: m.DatabaseName, Image: m.Image, Command: m.Command, CommandSource: m.CommandSource,
		CopyMode: m.CopyMode, Status: m.Status, Reason: m.Reason, ExitCode: m.ExitCode, DurationMS: m.DurationMS, Output: m.Output,
		CreatedAt: m.CreatedAt, FinishedAt: m.FinishedAt,
		BackupID: m.BackupID, BackupStartedAt: m.BackupStartedAt, Health: m.Health,
	}
	if hidden {
		res.Database, res.Command, res.Reason, res.Output, res.Health, res.DetailsHidden = "hidden", "", "", "", "", true
		return res
	}
	if m.SchemaDiff != "" {
		var d dbschema.Result
		if json.Unmarshal([]byte(m.SchemaDiff), &d) == nil {
			res.SchemaDiff = &d
		}
	}
	return res
}

// rehearsalService is version with every reference to database pointing at the copy instead.
func rehearsalService(version store.DesiredService, database, branch string) store.DesiredService {
	refs := make(map[string]store.DatabaseEnvRef, len(version.DatabaseEnv))
	for k, ref := range version.DatabaseEnv {
		if ref.Database == database {
			ref.Database, ref.Instance = branch, ""
		}
		refs[k] = ref
	}
	version.DatabaseEnv = refs
	if a := version.DatabaseAttachment; a != nil && a.DatabaseName == database {
		c := *a
		c.DatabaseName, c.InstanceID = branch, ""
		version.DatabaseAttachment = &c
	}
	return version
}
