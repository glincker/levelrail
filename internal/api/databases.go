package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// databaseControllerName duplicates the controller's name format, so the two must stay in sync.
func databaseControllerName(dbName string) string {
	return "database/" + dbName
}

// databaseResource NodeID is response-only on update; placement changes go through PUT .../node.
type databaseResource struct {
	// ManagedByStack is response-only: the owning stack, omitted when none.
	ManagedByStack string `json:"managed_by_stack,omitempty"`
	Name           string `json:"name"`
	// InstanceID is response-only, on GET of one database: it differs after a delete and recreate under the same name.
	InstanceID string `json:"instance_id,omitempty"`
	Engine     string `json:"engine"`
	Version    string `json:"version"`
	// VersionResolution is response-only: set when the request omitted the version or sent "latest".
	VersionResolution *versionResolution `json:"version_resolution,omitempty"`
	NodeID            string             `json:"node_id,omitempty"`
	// NodeName and NodeIsLocal are response-only display fields, see
	// appResource.
	NodeName    string `json:"node_name,omitempty"`
	NodeIsLocal bool   `json:"node_is_local,omitempty"`
	// AutoPlaced is response-only and true only when create picked a non-local node.
	AutoPlaced bool `json:"auto_placed,omitempty"`
	// ProjectID is response-only except at create; change it via PUT .../project.
	ProjectID string `json:"project_id,omitempty"`
	// Backup fields are response-only; set them via PUT and DELETE .../backup-schedule.
	BackupTargetID   string `json:"backup_target_id,omitempty"`
	BackupSchedule   string `json:"backup_schedule,omitempty"`
	BackupRetain     int    `json:"backup_retain,omitempty"`
	BackupRetainDays int    `json:"backup_retain_days,omitempty"`
	BackupPaused     bool   `json:"backup_paused,omitempty"`
	BackupTimezone   string `json:"backup_timezone,omitempty"`
	// Public access fields are response-only; set them via PUT and DELETE .../public-access.
	PubliclyAccessible bool   `json:"publicly_accessible,omitempty"`
	PublicPort         int    `json:"public_port,omitempty"`
	PublicBindAddress  string `json:"public_bind_address,omitempty"`
	// Resources is set through PUT .../resources, since there is no general update route for databases.
	Resources *store.ServiceResources `json:"resources,omitempty"`
	// ExistingVolume is request-only: "reuse" or "discard" what a deleted
	// database of the same name left behind (see database_leftover_volume.go).
	// It is stored with the record and applied by the reconciler.
	ExistingVolume string `json:"existing_volume,omitempty"`
	// ConfirmVolume is request-only: the database name, required for a root caller
	// to reuse a kept volume whose owner was never recorded.
	ConfirmVolume string `json:"confirm_volume,omitempty"`
	// ProvisionState is response-only: "pending" or "failed" while the
	// database has no running container yet, empty once it is created.
	ProvisionState  string `json:"provision_state,omitempty"`
	ProvisionReason string `json:"provision_reason,omitempty"`
	// ResourcesAppliedLive: see appResource's identically-named field
	// doc comment. Only ever set by handleSetDatabaseResources; every
	// other handler returning a databaseResource leaves it false.
	ResourcesAppliedLive bool `json:"resources_applied_live,omitempty"`
	// startSuspended is set by restores that fill the data volume before the first start.
	startSuspended bool
	// Suspended is response-only; set it via POST .../stop and .../start.
	Suspended bool `json:"suspended,omitempty"`
	// Sleeping is response-only: suspended by database sleep rather than stopped by hand.
	Sleeping bool `json:"sleeping,omitempty"`
	// BackupSkippedAt and BackupSkipReason are response-only: the last scheduled backup that was not attempted.
	BackupSkippedAt  string `json:"backup_skipped_at,omitempty"`
	BackupSkipReason string `json:"backup_skip_reason,omitempty"`
	// TLSEnabled is computed on read and not settable, since TLS activates automatically at creation.
	TLSEnabled bool `json:"tls_enabled,omitempty"`
	// TLS and Auth are request-only create options for Redis, Valkey and KeyDB:
	// tls is required, optional or off, auth is auto (generate a sealed password) or none.
	TLS  string `json:"tls,omitempty"`
	Auth string `json:"auth,omitempty"`
	// PoolerEnabled is response-only; set it via POST and DELETE .../pooler.
	PoolerEnabled bool `json:"pooler_enabled,omitempty"`
	// PoolerPoolSize and PoolerMaxClientConn are response-only per-database overrides.
	PoolerPoolSize      int `json:"pooler_pool_size,omitempty"`
	PoolerMaxClientConn int `json:"pooler_max_client_conn,omitempty"`
}

func toDatabaseResource(d store.DesiredDatabase) databaseResource {
	return databaseResource{
		Name:                d.Name,
		Engine:              d.Engine,
		Version:             d.Version,
		NodeID:              d.NodeID,
		ProjectID:           d.ProjectID,
		BackupTargetID:      d.BackupTargetID,
		BackupSchedule:      d.BackupSchedule,
		BackupRetain:        d.BackupRetain,
		BackupRetainDays:    d.BackupRetainDays,
		BackupPaused:        d.BackupPaused,
		BackupTimezone:      d.BackupTimezone,
		PubliclyAccessible:  d.PubliclyAccessible,
		PublicPort:          d.PublicPort,
		PublicBindAddress:   d.PublicBindAddress,
		Resources:           d.Resources,
		Suspended:           d.Suspended,
		BackupSkippedAt:     d.BackupSkippedAt,
		BackupSkipReason:    d.BackupSkipReason,
		PoolerEnabled:       d.PoolerEnabled,
		PoolerPoolSize:      d.PoolerPoolSize,
		PoolerMaxClientConn: d.PoolerMaxClientConn,
	}
}

// toDatabaseResourceWithStatus adds TLSEnabled, which needs a secrets lookup the pure converter cannot do.
func (rt *Router) toDatabaseResourceWithStatus(ctx context.Context, d store.DesiredDatabase) databaseResource {
	res := toDatabaseResource(d)
	rt.placementResolver(ctx).stampDatabase(&res)
	res.TLSEnabled = rt.databaseTLSEnabled(ctx, d)
	rt.stampProvisionState(ctx, &res)
	return res
}

// A lookup error reports TLS as not enabled rather than failing the request, since this is display-only.
func (rt *Router) databaseTLSEnabled(ctx context.Context, d store.DesiredDatabase) bool {
	if rt.secrets == nil || !database.ServerTLSEngine(d.Engine) {
		return false
	}
	exists, err := rt.secrets.Exists(ctx, d.Name, database.TLSCertEnvKey)
	if err != nil {
		return false
	}
	return exists
}

// databaseTLSStatuses is databaseTLSEnabled batched over every
// TLS-capable database in dbs, via one ExistsForServices call instead of
// an Exists call per database (the N+1 handleListDatabases used to make).
func (rt *Router) databaseTLSStatuses(ctx context.Context, dbs []store.DesiredDatabase) map[string]bool {
	if rt.secrets == nil {
		return nil
	}
	names := make([]string, 0, len(dbs))
	for _, d := range dbs {
		if database.ServerTLSEngine(d.Engine) {
			names = append(names, d.Name)
		}
	}
	statuses, err := rt.secrets.ExistsForServices(ctx, names, database.TLSCertEnvKey)
	if err != nil {
		return nil
	}
	return statuses
}

func (d databaseResource) toDesiredDatabase() store.DesiredDatabase {
	return store.DesiredDatabase{
		Name:    d.Name,
		Engine:  d.Engine,
		Version: d.Version,
		// Size preset and leftover-volume choice are desired state: stored now, applied by the reconciler.
		Resources:      d.Resources,
		ExistingVolume: d.ExistingVolume,
	}
}

// databaseListResource batches status so the list needs no per-database conditions call.
type databaseListResource struct {
	databaseResource
	Status   appStatusSummary          `json:"status"`
	External *externalDatabaseResource `json:"external,omitempty"`
	Tags     []string                  `json:"tags,omitempty"`
}

// Engines are checked against the embedded registry, so adding an engine needs no change here.
// validDatabaseName keeps a database name safe to embed in container names, DNS labels and engine tooling.
func validDatabaseName(name string) bool {
	return len(name) <= 63 && !strings.HasSuffix(name, spec.CanaryNameSuffix) && gitSourceDatabaseNamePattern.MatchString(name) && store.ServiceNameNamespaceProblem(name) == ""
}

func validateDatabaseResource(d databaseResource) error {
	if err := validateDatabaseIdentity(d); err != nil {
		return err
	}
	if d.Version == "" {
		return errors.New("version is required")
	}
	if err := validateServiceResources(d.Resources); err != nil {
		return err
	}
	return database.ValidateEngineVersion(d.Engine, d.Version)
}

// validateDatabaseIdentity is the cheap name and engine check that runs before any registry lookup.
func validateDatabaseIdentity(d databaseResource) error {
	if d.Name == "" {
		return errors.New("name is required")
	}
	if !validDatabaseName(d.Name) {
		return errors.New("name must be 1-63 characters: lowercase letters, digits and hyphens, starting with a letter")
	}
	supported, err := store.IsSupportedEngine(d.Engine)
	if err != nil {
		// A registry parse failure is a build-time invariant, so it is an error rather than treating every engine as valid.
		return fmt.Errorf("check supported database engines: %w", err)
	}
	if !supported || (d.Engine == store.EngineDynamoDB && !experimental.Enabled(experimental.DynamoDB)) {
		return errors.New("unsupported engine")
	}
	return spec.CheckDatabaseNameForEngine(d.Engine, d.Name)
}

func databaseSearchTerm(r *http.Request) string {
	return strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
}

// databaseMatches reports whether the lower case term q is part of the name or engine; an empty q matches all.
func databaseMatches(q, name, engine string) bool {
	return strings.Contains(strings.ToLower(name), q) || strings.Contains(strings.ToLower(engine), q)
}

// handleListDatabases batches status and TLS lookups, avoiding a query per database.
func (rt *Router) handleListDatabases(w http.ResponseWriter, r *http.Request) {
	tagFilter := ""
	if raw := r.URL.Query().Get("tag"); raw != "" {
		name, err := validateTagName(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		tagFilter = name
	}
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		rt.logger.Error("api: list databases failed", slog.String("error", err.Error()))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.internalError(w, "api: list databases: visibility", err)
		return
	}
	visibleDBs := dbs[:0:0]
	for _, d := range dbs {
		if canSee(d.Name) {
			visibleDBs = append(visibleDBs, d)
		}
	}
	dbs = visibleDBs
	match, err := rt.labelFilter(r, store.LabelKindDatabase)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if match != nil {
		labelled := dbs[:0:0]
		for _, d := range dbs {
			if match(d.Name) {
				labelled = append(labelled, d)
			}
		}
		dbs = labelled
	}
	if project := r.URL.Query().Get("project"); project != "" {
		inProject := dbs[:0:0]
		for _, d := range dbs {
			if d.ProjectID == project {
				inProject = append(inProject, d)
			}
		}
		dbs = inProject
	}
	if dbs, err = rt.filterDatabasesByEnvironment(r, dbs); err != nil {
		rt.internalError(w, "api: list databases: environment filter", err)
		return
	}

	if q := databaseSearchTerm(r); q != "" {
		found := dbs[:0:0]
		for _, d := range dbs {
			if databaseMatches(q, d.Name, d.Engine) {
				found = append(found, d)
			}
		}
		dbs = found
	}

	tlsStatuses := rt.databaseTLSStatuses(r.Context(), dbs)

	placement := rt.placementResolver(r.Context())
	pending := rt.pendingDatabases(r.Context())
	owners := rt.loadStackOwners(r.Context())
	statuses, sleeping, err := rt.databaseStatusSummaries(r.Context(), dbs)
	if err != nil {
		rt.internalError(w, "api: list databases: status", err)
		return
	}
	out := make([]databaseListResource, 0, len(dbs))
	for _, d := range dbs {
		res := toDatabaseResource(d)
		res.ManagedByStack = owners.of("Database", "Database/"+d.Name)
		placement.stampDatabase(&res)
		res.TLSEnabled = tlsStatuses[d.Name]
		if pending[d.Name] {
			rt.stampProvisionState(r.Context(), &res)
		}
		res.Sleeping = sleeping[d.Name]
		out = append(out, databaseListResource{databaseResource: res, Status: statuses[d.Name]})
	}
	out = rt.appendExternalDatabases(r, canSee, out)
	if out, err = rt.stampDatabaseListTags(r.Context(), out, tagFilter); err != nil {
		rt.internalError(w, "api: list databases: tags", err)
		return
	}
	writeJSON(w, http.StatusOK, pageQueryDefault(w, r, out, appListMaxLimit))
}

// databaseStatusSummaries gives each database the status the database list
// shows for it, plus which of them are asleep.
func (rt *Router) databaseStatusSummaries(ctx context.Context, dbs []store.DesiredDatabase) (map[string]appStatusSummary, map[string]bool, error) {
	controllers := make([]string, len(dbs))
	for i, d := range dbs {
		controllers[i] = databaseControllerName(d.Name)
	}
	conds, err := rt.deploys.GetConditionsForControllers(ctx, controllers)
	if err != nil {
		return nil, nil, err
	}
	marked, err := rt.sleepingDatabases(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[string]appStatusSummary, len(dbs))
	asleep := make(map[string]bool, len(dbs))
	for _, d := range dbs {
		out[d.Name] = summarizeDatabaseConditions(conds[databaseControllerName(d.Name)])
		// A mark on a running database is stale, and conditions lag the stop.
		if d.Suspended && marked[d.Name] {
			out[d.Name], asleep[d.Name] = appStatusSummary{Label: asleepStatusLabel, Variant: "muted"}, true
		}
	}
	return out, asleep, nil
}

// createDesiredDatabase is shared with restore-as-new so both creates take the same conflict and store path.
// A postgres database is created even before credentials exist; the reconciler reports that as a condition.
func (rt *Router) createDesiredDatabase(w http.ResponseWriter, r *http.Request, req databaseResource) bool {
	if err := validateDatabaseResource(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	if err := validateCacheAccess(req.Engine, req.TLS, req.Auth); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	}
	if choice, ok := validExistingVolume(req.ExistingVolume); ok {
		req.ExistingVolume = choice
	} else {
		writeError(w, http.StatusBadRequest, "existing_volume must be \"reuse\" or \"discard\"")
		return false
	}
	if !rt.validateCreateBackup(w, r, req) {
		return false
	}
	req.ProjectID = defaultProjectFor(r, req.ProjectID)
	if err := rt.authorizeProjectRef(r, AbilityWrite, req.ProjectID); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, "unknown project_id")
			return false
		}
		rt.internalError(w, "api: create database: check project failed", err, slog.String("project_id", req.ProjectID))
		return false
	}
	defaultEnvID, envOK := rt.defaultEnvironmentFor(w, r, req.ProjectID)
	if !envOK {
		return false
	}

	_, err := rt.databases.GetDesiredDatabase(r.Context(), req.Name)
	if err == nil {
		rt.writeDatabaseNameTaken(w, r, "a database with this name already exists", req.Name)
		return false
	}
	if !errors.Is(err, store.ErrDatabaseNotFound) {
		rt.internalError(w, "api: create database: check existing failed", err, slog.String("name", req.Name))
		return false
	}

	if other, err := rt.nameTakenByOtherKind(r.Context(), req.Name, store.NameKindDatabase, true); err != nil {
		rt.internalError(w, "api: create database: check name failed", err, slog.String("name", req.Name))
		return false
	} else if other || spec.IsReservedName(req.Name) {
		writeError(w, http.StatusConflict, msgNameUnavailable)
		return false
	}

	if err := rt.clearStaleSecretNamespace(r.Context(), req.Name); err != nil {
		if errors.Is(err, errAppNameTaken) {
			writeError(w, http.StatusConflict, msgNameUnavailable)
			return false
		}
		rt.internalError(w, "api: create database: clear stale secrets failed", err, slog.String("name", req.Name))
		return false
	}

	if !rt.leftoverChoiceAllowed(w, r, req.Name, req.NodeID, rt.teamOfProjectID(r.Context(), req.ProjectID), req.ExistingVolume, req.ConfirmVolume) {
		return false
	}
	if rt.refuseIncompatibleLeftover(w, r, req) {
		return false
	}

	pending, err := rt.databaseTeardownPending(r.Context(), req.Name, req.NodeID)
	if err != nil {
		rt.internalError(w, "api: create database: check pending teardown failed", err, slog.String("name", req.Name))
		return false
	}
	if pending {
		writeError(w, http.StatusConflict, "a database with this name is still being removed from this node; try again shortly")
		return false
	}

	dbReserve := serviceReservation(req.Resources, 1)
	quotaRelease, quotaOK := rt.admitQuotaOrWrite(w, r, req.ProjectID, store.ResourceOwner{},
		quota.Amounts{Databases: 1, MemoryBytes: dbReserve.MemoryBytes, NanoCPUs: dbReserve.NanoCPUs})
	if !quotaOK {
		return false
	}
	defer quotaRelease()

	// The TLS mode is written before the row, so old rows go first and the insert must not repeat that.
	preparer, canPrepare := rt.databases.(preparedDatabaseCreator)
	prepared := canPrepare && req.TLS != ""
	if prepared {
		if err := preparer.ForgetDatabaseNameSettings(r.Context(), req.Name); err != nil {
			rt.internalError(w, "api: create database: clear old settings failed", err, slog.String("name", req.Name))
			return false
		}
	}
	if !rt.applyCacheAccessAtCreate(w, r, req) {
		return false
	}
	req.TLS, req.Auth = "", ""
	desired := req.toDesiredDatabase()
	desired.Suspended = req.startSuspended
	insert := rt.insertDesiredDatabase
	if prepared {
		insert = preparer.CreatePreparedDesiredDatabase
	}
	if err := insert(r.Context(), desired); err != nil {
		if errors.Is(err, store.ErrDatabaseExists) {
			rt.writeDatabaseNameTaken(w, r, "a database with this name already exists", req.Name)
			return false
		}
		if errors.Is(err, store.ErrInvalidServiceName) {
			writeError(w, http.StatusBadRequest, err.Error())
			return false
		}
		rt.internalError(w, "api: create database failed", err, slog.String("name", req.Name))
		return false
	}
	rt.recordDatabaseVolumeOwner(r, req.Name, req.NodeID, req.ProjectID, req.ExistingVolume)
	req.ExistingVolume = ""
	req.ProvisionState = provisionStatePending
	rt.enableTLSAtCreate(r.Context(), req.Name, req.Engine)
	rt.enablePoolerAtCreate(r.Context(), req.Name, req.Engine)

	if req.BackupSchedule != "" {
		if err := rt.databases.SetDatabaseBackupSchedule(r.Context(), req.Name, req.BackupTargetID, req.BackupSchedule, req.BackupRetain, req.BackupRetainDays); err != nil {
			rt.logger.Error("api: create database: store backup schedule failed", slog.String("error", err.Error()), slog.String("name", req.Name))
			rt.partialFailure(w, "The database was created, but its backup schedule was not saved. Open the database and set the schedule under Backups.")
			return false
		}
	} else {
		rt.autoProtectDatabase(r.Context(), req.Name, req.Engine)
	}

	if req.ProjectID != "" {
		if err := rt.databases.UpdateDatabaseProject(r.Context(), req.Name, req.ProjectID); err != nil {
			rt.logger.Error("api: create database: assign project failed", slog.String("error", err.Error()), slog.String("name", req.Name), slog.String("project_id", req.ProjectID))
			rt.partialFailure(w, "The database was created, but it was not added to the project. Open the database and set its project.")
			return false
		}
	}

	if defaultEnvID != "" {
		if err := rt.setDatabaseEnvironment(r.Context(), req.Name, defaultEnvID); err != nil {
			rt.logger.Error("api: create database: assign default environment failed", slog.String("error", err.Error()), slog.String("name", req.Name), slog.String("environment_id", defaultEnvID))
			rt.partialFailure(w, "The database was created, but it was not added to the default environment. Open the database and set its environment.")
			return false
		}
	}

	// SaveDesiredDatabase never writes node_id, so placement needs this trailing update.
	if req.NodeID != "" {
		if err := rt.databases.UpdateDatabaseNode(r.Context(), req.Name, req.NodeID); err != nil {
			rt.logger.Error("api: create database: assign node failed", slog.String("error", err.Error()), slog.String("name", req.Name), slog.String("node_id", req.NodeID))
			rt.partialFailure(w, "The database was created, but it was not placed on the chosen server. Open the database and set its server.")
			return false
		}
	}
	rt.beginProvision(r.Context(), req.Name)
	return true
}

// databaseCreator is the atomic insert the real store offers; stores without it fall back to a plain save.
type databaseCreator interface {
	CreateDesiredDatabase(ctx context.Context, d store.DesiredDatabase) error
}

// preparedDatabaseCreator splits the insert from the old-settings cleanup, for settings written before the row.
type preparedDatabaseCreator interface {
	ForgetDatabaseNameSettings(ctx context.Context, name string) error
	CreatePreparedDesiredDatabase(ctx context.Context, d store.DesiredDatabase) error
}

func (rt *Router) insertDesiredDatabase(ctx context.Context, d store.DesiredDatabase) error {
	if c, ok := rt.databases.(databaseCreator); ok {
		return c.CreateDesiredDatabase(ctx, d)
	}
	return rt.databases.SaveDesiredDatabase(ctx, d)
}

// maxCreateBody bounds a database create payload, which is a small JSON object.
const maxCreateBody = 1 << 20

// handleCreateDatabase rejects an existing name and treats an explicit node_id as a placement override.
func (rt *Router) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCreateBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var req databaseResource
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	// The registry lookup runs before the name lock so a slow registry never blocks other creates.
	if (req.Version == "" || req.Version == latestVersionKeyword) && validateDatabaseIdentity(req) == nil {
		if !rt.applyLatestDatabaseVersion(w, r, &req) {
			return
		}
	}
	defer lockAppName(req.Name)()
	// The earlier check ran unlocked; an app create may have taken the name since.
	if other, err := rt.nameTakenByOtherKind(r.Context(), req.Name, store.NameKindDatabase, true); err != nil {
		rt.internalError(w, "api: create database: recheck name failed", err, slog.String("name", req.Name))
		return
	} else if other {
		writeError(w, http.StatusConflict, msgNameUnavailable)
		return
	}
	if base, reserved := rt.reservedBranchName(r.Context(), req.Name); reserved {
		rt.writeDatabaseNameTaken(w, r, "name is reserved for pull request branches of database "+base+", choose another name", base)
		return
	}
	// Databases carry no domains, so placement never prefers the local
	// node for ingress reasons here.
	cp := &createPlacement{Kind: store.NodeMoveKindDatabase, Name: req.Name}
	if !rt.resolveCreateNodePlacement(w, r, body, &req.NodeID, &req.AutoPlaced, false, cp, "api: create database") {
		return
	}
	if rt.refuseNodeFull(r.Context(), w, req.NodeID) {
		return
	}

	if !rt.createDesiredDatabase(w, r, req) {
		return
	}
	rt.recordCreatePlacement(r.Context(), cp, req.NodeID)
	rt.changes.Publish(changeDatabases, req.Name)
	rt.nudgeReconciler()
	writeJSON(w, http.StatusCreated, req)
}

// handleGetDatabase handles GET /api/v1/databases/{name}.
func (rt *Router) handleGetDatabase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		if ext, eerr := rt.externalDatabases.GetExternalDatabase(r.Context(), name); eerr == nil {
			writeJSON(w, http.StatusOK, databaseListResource{
				databaseResource: databaseResource{Name: ext.Name, InstanceID: ext.CreatedAt, Engine: ext.Engine, NodeID: ext.NodeID, ProjectID: ext.ProjectID},
				Status:           externalStatusSummary(ext.HealthStatus),
				External:         ptrTo(rt.toExternalDatabaseResource(r.Context(), *ext)),
			})
			return
		}
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		rt.logger.Error("api: get database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	res := rt.toDatabaseResourceWithStatus(r.Context(), *d)
	res.ManagedByStack = rt.loadStackOwners(r.Context()).of("Database", "Database/"+d.Name)
	res.InstanceID = cmp.Or(d.InstanceID, d.CreatedAt)
	if d.Suspended {
		if res.Sleeping, err = rt.databaseAsleep(r.Context(), d.Name); err != nil {
			rt.internalError(w, "api: get database: sleep state", err, slog.String("name", name))
			return
		}
	}
	writeJSON(w, http.StatusOK, res)
}

// The data volume is kept on delete, so a mistaken delete never destroys data.
func (rt *Router) handleDeleteDatabase(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	defer lockAppName(name)()

	existing, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		rt.logger.Error("api: delete database: load failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	if r.URL.Query().Get("force") != "true" {
		users, err := rt.appsUsingDatabase(r.Context(), name)
		if err != nil {
			rt.logger.Error("api: delete database: list dependent apps failed", slog.String("error", err.Error()), slog.String("name", name))
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		if len(users) > 0 {
			msg, ok := rt.databaseInUseMessage(w, r, users)
			if !ok {
				return
			}
			writeError(w, http.StatusConflict, msg)
			return
		}
	}

	if err := rt.checkDatabaseDeletable(r.Context(), name); writeBranchBlock(w, err) {
		return
	}
	purge, ok := rt.requireDeleteDataConfirm(w, r, name)
	if !ok {
		return
	}
	var movedCopies []volumeTarget
	var snapshots []upgradeSnapshot
	if purge {
		if movedCopies, err = rt.databaseMovedCopies(r.Context(), *existing); err != nil {
			rt.internalError(w, "api: delete database: plan data removal failed", err, slog.String("name", name))
			return
		}
		if snapshots, err = rt.databaseUpgradeSnapshots(r.Context(), *existing); err != nil {
			rt.internalError(w, "api: delete database: plan snapshot removal failed", err, slog.String("name", name))
			return
		}
	}

	// Checked before credentials move or a teardown is recorded.
	if err := store.CheckWriteGuard(r.Context()); err != nil {
		rt.internalError(w, "api: delete database not run", err, slog.String("name", name))
		return
	}

	// Read while the row exists, and before anything moves so a failure refuses the whole delete.
	var undoSnap databaseUndoSnapshot
	if !purge {
		if undoSnap, err = rt.databaseSnapshot(r.Context(), *existing); err != nil {
			rt.internalError(w, "api: delete database: read environment failed", err, slog.String("name", name))
			return
		}
	}

	// An undo keeps the credentials parked, so a reused name sees nothing; a final delete erases them below.
	undoKept := !purge && rt.databaseUndoKept(r.Context())
	parked, rowGone := false, false
	if undoKept && rt.canParkSecrets() {
		if err := rt.parkDatabaseSecrets(r.Context(), name); err != nil {
			rt.internalError(w, "api: delete database: park credentials failed", err, slog.String("name", name))
			return
		}
		parked = true
		defer func() {
			if !rowGone {
				_ = rt.dropParkedDatabaseSecrets(context.WithoutCancel(r.Context()), name)
			}
		}()
	}

	if rt.execRuntime != nil {
		if err := rt.recordDatabaseTeardown(r.Context(), name, existing.NodeID, purge); err != nil {
			rt.internalError(w, "api: delete database: record teardown failed", err, slog.String("name", name))
			return
		}
	}

	err = rt.databases.DeleteDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if writeBranchBlock(w, err) {
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete database failed", err, slog.String("name", name))
		return
	}
	rowGone = true
	kept := rt.removeDataVolumes(context.WithoutCancel(r.Context()), "database/"+name, movedCopies)
	kept = append(kept, rt.removeUpgradeSnapshots(context.WithoutCancel(r.Context()), name, snapshots)...)
	rt.detachDatabaseRefs(r.Context(), w, r, name)
	// Under the name lock, right after the row went: a same-name create cannot write what this erase removes.
	var credErr error
	if !undoKept || parked {
		credErr = rt.eraseDatabaseCredentials(context.WithoutCancel(r.Context()), name)
		if credErr != nil {
			rt.logger.Error("api: delete database: erase credentials failed", slog.String("error", credErr.Error()), slog.String("name", name))
		}
	}
	if !purge {
		rt.rememberDeleted(context.WithoutCancel(r.Context()), r, store.RecentlyDeletedDatabase, name, undoSnap, rt.lastBackupRef(r.Context(), name))
		rt.dropOrphanParkedDatabase(context.WithoutCancel(r.Context()), name, parked)
	}
	rt.changes.Publish(changeDatabases, name)
	rt.nudgeReconciler()
	if credErr != nil {
		writeJSON(w, http.StatusAccepted, map[string]string{
			"status":  "credentials_pending",
			"message": "database removed, but its stored credentials could not be erased yet; they are cleared before the name is reused",
		})
		return
	}
	if terr := rt.runDatabaseTeardown(r.Context(), name, existing.NodeID, purge); terr != nil {
		writeJSON(w, http.StatusAccepted, map[string]any{
			"status":       statusTeardownPending,
			"message":      "database removed from desired state, but its container or data could not be removed yet and will be retried: " + terr.Error(),
			"volumes_kept": kept,
		})
		return
	}
	if len(kept) > 0 {
		writeJSON(w, http.StatusOK, dataKeptBody(kept))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// appsUsingDatabase returns the sorted names of apps whose env connections
// or attachment reference databaseName.
func (rt *Router) appsUsingDatabase(ctx context.Context, databaseName string) ([]string, error) {
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var users []string
	for _, svc := range services {
		if serviceUsesDatabase(svc, databaseName) {
			users = append(users, svc.Name)
		}
	}
	sort.Strings(users)
	return users, nil
}

func serviceUsesDatabase(svc store.DesiredService, databaseName string) bool {
	if svc.DatabaseAttachment != nil && svc.DatabaseAttachment.DatabaseName == databaseName {
		return true
	}
	for _, ref := range svc.DatabaseEnv {
		if ref.Database == databaseName {
			return true
		}
	}
	return false
}

// reloadAndWriteDatabase reloads name's desired database and writes it as
// the response, the common tail every database-mutation handler in this
// file needs. logContext names the calling handler for the error log line.
func (rt *Router) reloadAndWriteDatabase(w http.ResponseWriter, r *http.Request, name, logContext string) {
	d, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if err != nil {
		rt.logger.Error("api: "+logContext+": reload after update failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, rt.toDatabaseResourceWithStatus(r.Context(), *d))
}

// setDatabaseNodeRequest is PUT /api/v1/databases/{name}/node's body,
// identical shape to setAppNodeRequest.
type setDatabaseNodeRequest struct {
	NodeID string `json:"node_id"`
}

// handleSetDatabaseNode is the database counterpart of handleSetAppNode.
func (rt *Router) handleSetDatabaseNode(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req setDatabaseNodeRequest
	if !decodeReq(w, r, &req) {
		return
	}

	req.NodeID = rt.canonicalNodeID(req.NodeID)
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusBadRequest, "unknown node_id"), nodeRef(req.NodeID)) {
		return
	}
	if req.NodeID != "" {
		if _, err := rt.nodes.GetNode(r.Context(), req.NodeID); errors.Is(err, store.ErrNodeNotFound) {
			writeError(w, http.StatusBadRequest, "unknown node_id")
			return
		} else if err != nil {
			rt.logger.Error("api: set database node: look up node failed", slog.String("error", err.Error()), slog.String("node_id", req.NodeID))
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}

	existing, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.logger.Error("api: set database node: load existing failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	oldNodeID := existing.NodeID

	// The old node's container is removed below, so no restore, import or move may be using it.
	if oldNodeID != req.NodeID {
		release, ok := rt.holdDatabase(w, r, name)
		if !ok {
			return
		}
		defer release()
		// Re-read under the hold: a move that finished just before changes which container to remove.
		current, err := rt.databases.GetDesiredDatabase(r.Context(), name)
		if err != nil {
			rt.logger.Error("api: set database node: reload failed", slog.String("error", err.Error()), slog.String("name", name))
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
		oldNodeID = current.NodeID
	}

	if err := rt.databases.UpdateDatabaseNode(r.Context(), name, req.NodeID); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if errors.Is(err, store.ErrDatabaseHasCopies) {
		writeError(w, http.StatusConflict, databaseHasCopiesMessage)
		return
	} else if errors.Is(err, store.ErrDatabaseUpgradeActive) {
		writeError(w, http.StatusConflict, databaseUpgradingMessage)
		return
	} else if err != nil {
		rt.logger.Error("api: set database node failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	if oldNodeID != req.NodeID {
		rt.teardownDatabaseContainer(name, oldNodeID)
	}

	rt.reloadAndWriteDatabase(w, r, name, "set database node")
}

// teardownDatabaseContainer persists the teardown job then runs it in the
// background; a failure leaves the job for RetryDatabaseTeardowns.
func (rt *Router) teardownDatabaseContainer(name, nodeID string) {
	rt.scheduleDatabaseTeardown(name, nodeID, false)
}

// setDatabaseProjectRequest is PUT /api/v1/databases/{name}/project's
// body, identical shape to setAppProjectRequest.
type setDatabaseProjectRequest struct {
	ProjectID string `json:"project_id"`
}

// handleSetDatabaseProject handles PUT /api/v1/databases/{name}/project
// (projects.go), the database counterpart to handleSetAppProject: same
// unknown-project-id 400, same empty-string-means-no-project convention.
func (rt *Router) handleSetDatabaseProject(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req setDatabaseProjectRequest
	if !decodeReq(w, r, &req) {
		return
	}

	if err := rt.authorizeProjectRef(r, AbilityWrite, req.ProjectID); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, "unknown project_id")
			return
		}
		rt.logger.Error("api: set database project: look up project failed", slog.String("error", err.Error()), slog.String("project_id", req.ProjectID))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	if !rt.authorizeAgentDestination(w, r, req.ProjectID) {
		return
	}

	quotaRelease, quotaOK := rt.admitDatabaseMoveQuota(w, r, name, req.ProjectID)
	if !quotaOK {
		return
	}
	defer quotaRelease()

	if err := rt.databases.UpdateDatabaseProject(r.Context(), name, req.ProjectID); errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	} else if err != nil {
		rt.logger.Error("api: set database project failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	rt.reloadAndWriteDatabase(w, r, name, "set database project")
}

// setDatabaseResourcesRequest is PUT /api/v1/databases/{name}/resources's
// body.
type setDatabaseResourcesRequest struct {
	Resources *store.ServiceResources `json:"resources"`
}

// Only Resources changes: the store's upsert leaves node, project, and backup columns untouched.
func (rt *Router) handleSetDatabaseResources(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req setDatabaseResourcesRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if err := validateServiceResources(req.Resources); err != nil {
		writeAppInvalid(w, err)
		return
	}

	// Held from the read to the save, so a delete in between cannot be undone by the upsert.
	defer lockAppName(name)()

	existing, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		rt.logger.Error("api: set database resources: check existing failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	desired := *existing
	desired.Resources = req.Resources
	quotaRelease, quotaOK := rt.admitDatabaseResizeQuota(w, r, *existing, req.Resources)
	if !quotaOK {
		return
	}
	defer quotaRelease()
	if err := rt.databases.SaveDesiredDatabase(r.Context(), desired); err != nil {
		rt.logger.Error("api: set database resources failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	saved, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if err != nil {
		rt.logger.Error("api: set database resources: reload after update failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	resp := rt.toDatabaseResourceWithStatus(r.Context(), *saved)
	resp.ResourcesAppliedLive = rt.applyResourcesLive(r.Context(), saved.NodeID, databaseContainerName(name), saved.Resources)
	writeJSON(w, http.StatusOK, resp)
}

// Conditions are the only place a postgres database waiting on credentials shows up.
func (rt *Router) handleDatabaseStatus(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	_, err := rt.databases.GetDesiredDatabase(r.Context(), name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		if ext, eerr := rt.externalDatabases.GetExternalDatabase(r.Context(), name); eerr == nil {
			writeJSON(w, http.StatusOK, externalConditions(*ext))
			return
		}
		writeError(w, http.StatusNotFound, "database not found")
		return
	}
	if err != nil {
		rt.logger.Error("api: database status: load database failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	conditions, err := rt.deploys.GetConditions(r.Context(), databaseControllerName(name))
	if err != nil {
		rt.logger.Error("api: database status failed", slog.String("error", err.Error()), slog.String("name", name))
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, conditions)
}
