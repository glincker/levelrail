package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ephemeralDatabaseName derives the desired_databases.name a preview's
// own instance of sourceKey (an app.yaml databases: key) reconciles
// against. Deterministic and collision-free the same way previewAppName
// itself is guaranteed to be (previewName is already unique per app/PR,
// sourceKey is unique within one app.yaml's databases: map).
func ephemeralDatabaseName(previewName, sourceKey string) string {
	return previewName + "-db-" + sourceKey
}

// provisionEphemeralDatabases provisions one database.Controller-managed
// instance per databases entry with EphemeralInPreviews set, reusing the
// exact same SaveDesiredDatabase call POST /api/v1/databases
// (createDesiredDatabase, databases.go) makes: this function only picks
// the name/engine/version and records the linkage, the reconcile loop's
// own dynamicSource (cmd/levelrail/main.go) already lists every
// desired_databases row on every pass and reconciles it, so a freshly
// saved row here needs no further wiring to actually become a running
// container.
//
// Idempotent and safe to call on every deploy for the same pull request
// (a synchronize push re-runs this exactly like it re-runs the rest of
// deployPreviewEnvironment): a tracking row already present for
// (previewEnvironmentID, sourceKey) short-circuits, so a redeploy never
// mints a second database or loses track of the first one, including
// after a crash between saving the desired database and saving its own
// tracking row (the next call finds no tracking row and safely re-saves
// the desired database, itself an upsert). Best-effort per entry: one
// database failing to provision is logged and skipped, never fails the
// whole preview deploy, matching ensurePreviewEnvironmentTier's own
// "one broken resource must not block others" reasoning.
//
// Returns every database this call provisioned or already owned, so the
// caller can decide whether exactly one exists and is eligible for
// automatic env attachment (deployPreviewSingle's own use of this).
//
// Also returns one note per database whose seedFrom restore started or
// fell back to an empty database, for the preview's status reason.
func (rt *Router) provisionEphemeralDatabases(ctx context.Context, appName, previewEnvironmentID, previewName string, databases map[string]spec.Database) ([]store.PreviewEphemeralDatabase, []string) {
	var provisioned []store.PreviewEphemeralDatabase
	var notes []string
	for key, d := range databases {
		if !d.EphemeralInPreviews {
			continue
		}
		p, created, err := rt.provisionOneEphemeralDatabase(ctx, previewEnvironmentID, previewName, key, d)
		if err != nil {
			rt.logger.Error("api: provision ephemeral preview database failed",
				slog.String("error", err.Error()),
				slog.String("preview_environment_id", previewEnvironmentID),
				slog.String("source_key", key))
			continue
		}
		provisioned = append(provisioned, p)
		if created && d.SeedFrom == spec.SeedFromLatest {
			notes = append(notes, rt.seedEphemeralFromParent(ctx, appName, key, p)...)
		}
	}
	return provisioned, notes
}

func (rt *Router) seedPreviewDatabaseNotes(ctx context.Context, source string, db store.PreviewEphemeralDatabase) []string {
	notes, _ := rt.seedPreviewDatabase(ctx, source, db, db.Engine, false)
	return notes
}

// seedEphemeralFromParent restores the newest succeeded backup of the
// parent database (the one named by the app.yaml key) into the preview
// database through the existing clone restore path, so the preview gets its
// own generated credentials and none of the parent's secrets.
func (rt *Router) seedEphemeralFromParent(ctx context.Context, appName, parentName string, db store.PreviewEphemeralDatabase) []string {
	if !rt.seedSourceAllowed(ctx, appName, parentName) {
		return []string{"seedFrom skipped: " + seedRefusedMessage(parentName) + ", " + db.DatabaseName + " is empty"}
	}
	parent, err := rt.databases.GetDesiredDatabase(ctx, parentName)
	if err != nil {
		return []string{"seedFrom skipped: database " + parentName + " was not found, " + db.DatabaseName + " is empty"}
	}
	if parent.Engine != db.Engine {
		return []string{"seedFrom skipped: " + parentName + " is " + parent.Engine + " but the preview database is " + db.Engine + ", " + db.DatabaseName + " is empty"}
	}
	return rt.seedPreviewDatabaseNotes(ctx, parentName, db)
}

// The bool is true only when this call created the database, so a
// redeploy never re-seeds one that already holds data.
func (rt *Router) provisionOneEphemeralDatabase(ctx context.Context, previewEnvironmentID, previewName, sourceKey string, d spec.Database) (store.PreviewEphemeralDatabase, bool, error) {
	if store.IsBranchDeployID(previewEnvironmentID) {
		return rt.provisionBranchDatabase(ctx, previewEnvironmentID, previewName, sourceKey, d)
	}
	existing, err := rt.previewEnvironments.GetPreviewEphemeralDatabaseByPreviewAndKey(ctx, previewEnvironmentID, sourceKey)
	if err == nil {
		return *existing, false, rt.clearBranchDatabaseTeardown(ctx, existing)
	}
	if !errors.Is(err, store.ErrPreviewEphemeralDatabaseNotFound) {
		return store.PreviewEphemeralDatabase{}, false, fmt.Errorf("check existing ephemeral database: %w", err)
	}

	version, err := ephemeralDatabaseVersion(d)
	if err != nil {
		return store.PreviewEphemeralDatabase{}, false, err
	}

	dbName := ephemeralDatabaseName(previewName, sourceKey)
	// A row without a tracking row is this function's own crash leftover, so only a new name is checked.
	if _, gerr := rt.databases.GetDesiredDatabase(ctx, dbName); errors.Is(gerr, store.ErrDatabaseNotFound) {
		if verr := rt.refuseExistingDatabaseVolume(ctx, dbName); verr != nil {
			return store.PreviewEphemeralDatabase{}, false, verr
		}
	} else if gerr != nil {
		return store.PreviewEphemeralDatabase{}, false, fmt.Errorf("check desired database %q: %w", dbName, gerr)
	}
	if err := rt.databases.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: dbName, Engine: d.Engine, Version: version}); err != nil {
		return store.PreviewEphemeralDatabase{}, false, fmt.Errorf("save desired database %q: %w", dbName, err)
	}

	id, err := store.NewPreviewEphemeralDatabaseID()
	if err != nil {
		return store.PreviewEphemeralDatabase{}, false, fmt.Errorf("mint ephemeral database id: %w", err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	p := store.PreviewEphemeralDatabase{
		ID:                   id,
		PreviewEnvironmentID: previewEnvironmentID,
		DatabaseName:         dbName,
		SourceKey:            sourceKey,
		Engine:               d.Engine,
		Version:              version,
		Status:               store.PreviewEphemeralDatabaseStatusProvisioned,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := rt.previewEnvironments.SavePreviewEphemeralDatabase(ctx, p); err != nil {
		return store.PreviewEphemeralDatabase{}, false, fmt.Errorf("save ephemeral database tracking row: %w", err)
	}
	return p, true, nil
}

// errDatabaseVolumeExists refuses a database whose data volume was there first: teardown would delete someone else's data.
var errDatabaseVolumeExists = errors.New("a data volume of this name already exists")

func (rt *Router) refuseExistingDatabaseVolume(ctx context.Context, dbName string) error {
	if rt.orphanedVolumes == nil {
		return nil
	}
	existing, err := rt.orphanedVolumes.ListNamedVolumes(ctx)
	if err != nil {
		return fmt.Errorf("check data volumes of %q: %w", dbName, err)
	}
	names := databaseVolumeNames(dbName)
	for _, v := range existing {
		if slices.Contains(names, v.Name) {
			return fmt.Errorf("%w: %s", errDatabaseVolumeExists, v.Name)
		}
	}
	return nil
}

// ephemeralDatabaseVersion is the version to run, or an error for an engine this control plane does not offer.
func ephemeralDatabaseVersion(d spec.Database) (string, error) {
	if d.Engine == spec.EngineDynamoDB && !experimental.Enabled(experimental.DynamoDB) {
		return "", fmt.Errorf("engine %q is not supported", d.Engine)
	}
	switch {
	case d.Version != "":
		return d.Version, nil
	case d.Engine == spec.EngineDocumentDB:
		return documentDBDefaultVersion, nil
	case d.Engine == spec.EngineDynamoDB:
		return dynamoDBDefaultVersion, nil
	}
	return "latest", nil
}

// attachEphemeralDatabase points previewName's own DesiredService at
// db's connection string (the same PUT /api/v1/apps/{name}/database
// mechanism, store.DatabaseAttachment/UpdateServiceDatabaseAttachment,
// an operator would use by hand), then bumps its restart nonce
// (RestartService) so the next reconcile pass recreates its container
// with the new env rather than waiting for an unrelated future deploy to
// do so, matching this codebase's existing "an attachment change applies
// to freshly (re)created containers" contract (handleClearAppDatabase's
// own doc comment) rather than leaving it stuck until the next commit.
//
// Only called for a single-service preview with exactly one ephemeral
// database (deployPreviewSingle): store.DatabaseAttachment carries one
// connection per service, so a preview with more than one ephemeral
// database, or a multi-service fan-out where it's ambiguous which
// sibling should own the attachment, is left for an operator to wire by
// hand, the same as any other database attachment on any other app.
// Logged and non-fatal: this is a convenience on top of a working
// preview, not a precondition for one.
func (rt *Router) attachEphemeralDatabase(ctx context.Context, previewName string, db store.PreviewEphemeralDatabase) bool {
	att := &store.DatabaseAttachment{
		DatabaseName: db.DatabaseName,
		EnvVar:       defaultDatabaseAttachmentEnvVar,
		Field:        defaultDatabaseAttachmentField,
	}
	if !database.SupportsField(db.Engine, att.Field) {
		return false
	}
	if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, previewName, att); err != nil {
		rt.logger.Error("api: attach ephemeral preview database failed", slog.String("error", err.Error()), slog.String("preview_app", previewName), slog.String("database", db.DatabaseName))
		return false
	}
	if err := rt.apps.RestartService(ctx, previewName); err != nil {
		rt.logger.Error("api: restart preview after database attachment failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		return false
	}
	return true
}

// teardownPreviewEphemeralDatabases tears down every ephemeral database
// preview_environments row previewEnvironmentID owns: stops and removes
// its container (database.Controller.Teardown, resolved against the
// local runtime the same way ordinary managed databases run today; see
// ephemeralDatabaseName's own doc comment, previews have no node
// placement of their own yet), deletes its desired_databases row, then
// its own tracking row, in that order so a crash always leaves something
// concrete behind for a retry to find: the tracking row survives (with
// status teardown_failed and a reason) until every step has actually
// succeeded, mirroring teardownPreviewRecord's identical ordering for
// preview_environments itself.
//
// Synchronous, unlike teardownServiceContainers' fire-and-forget
// goroutine for an ordinary app's containers: a database holds data an
// operator was promised gets destroyed with no recovery path, so its
// removal must be a real, observable, retryable outcome, not a
// best-effort background cleanup an operator has no way to check on.
//
// Returns the database_name of every ephemeral database left undeleted,
// for teardownPreviewRecord to fold into its own partial-failure
// reporting; nil means every ephemeral database (zero or more) was fully
// torn down.
func (rt *Router) teardownPreviewEphemeralDatabases(ctx context.Context, previewEnvironmentID string) []string {
	dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, previewEnvironmentID)
	if err != nil {
		rt.logger.Error("api: teardown ephemeral preview databases: list failed", slog.String("error", err.Error()), slog.String("preview_environment_id", previewEnvironmentID))
		return []string{previewEnvironmentID + ":list-failed"}
	}
	return rt.teardownEphemeralDatabases(ctx, dbs)
}

// teardownEphemeralDatabases removes dbs and returns the names of those left undeleted.
func (rt *Router) teardownEphemeralDatabases(ctx context.Context, dbs []store.PreviewEphemeralDatabase) []string {
	var failed []string
	for _, d := range dbs {
		if err := rt.teardownOneEphemeralDatabase(ctx, d); err != nil {
			rt.logger.Error("api: teardown ephemeral preview database failed", slog.String("error", err.Error()), slog.String("database", d.DatabaseName))
			now := time.Now().UTC().Format(time.RFC3339Nano)
			if errors.Is(err, errEphemeralDatabaseRefused) {
				// Terminal: nothing was touched and a retry cannot succeed until the branches are dealt with.
				rt.logger.Warn("api: ephemeral preview database kept", slog.String("database", d.DatabaseName))
			}
			if updErr := rt.previewEnvironments.UpdatePreviewEphemeralDatabaseStatus(ctx, d.ID, store.PreviewEphemeralDatabaseStatusTeardownFailed, err.Error(), now); updErr != nil {
				rt.logger.Error("api: record ephemeral preview database teardown failure failed", slog.String("error", updErr.Error()), slog.String("database", d.DatabaseName))
			}
			failed = append(failed, d.DatabaseName)
			continue
		}
	}
	return failed
}

// teardownOneEphemeralDatabase removes d's container (if the runtime is
// configured at all; nil execRuntime is a valid "not configured on this
// control plane" state, the same tolerance teardownServiceContainers
// itself already has), then its desired_databases row, then its own
// tracking row. Idempotent: a database already gone at any of these
// three steps (container never created, desired_databases row already
// deleted, tracking row already deleted) is treated as success, not a
// failure, so a retried teardown always converges instead of getting
// stuck re-reporting the same already-finished step.
func (rt *Router) teardownOneEphemeralDatabase(ctx context.Context, d store.PreviewEphemeralDatabase) error {
	cur, err := rt.databases.GetDesiredDatabase(ctx, d.DatabaseName)
	if err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
		return fmt.Errorf("load database: %w", err)
	}
	if err == nil && d.InstanceID != "" && cur.InstanceID != d.InstanceID {
		return rt.dropEphemeralDatabaseClaim(ctx, d)
	}
	instanceID := ""
	if err == nil {
		instanceID = cur.InstanceID
	}
	// A protected branch or a parent with live children must keep its container and data.
	if err := rt.checkDatabaseDeletable(ctx, d.DatabaseName); isBranchBlock(err) {
		return fmt.Errorf("%w: %s", errEphemeralDatabaseRefused, branchBlockMessage(err))
	}
	if instanceID != "" && !cur.Suspended {
		// Suspended first, so the reconciler neither restarts the container nor settles the volume meanwhile.
		if err := rt.databases.UpdateDatabaseSuspended(ctx, d.DatabaseName, true); err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
			return fmt.Errorf("suspend database: %w", err)
		}
	}
	if _, same, err := rt.reloadEphemeralDatabase(ctx, d.DatabaseName, instanceID); err != nil {
		return err
	} else if !same {
		if instanceID != "" && !cur.Suspended {
			// The suspend above landed on the database that took the name.
			if err := rt.databases.StartDatabaseUnlessUpgrading(ctx, d.DatabaseName); err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
				return fmt.Errorf("resume database: %w", err)
			}
		}
		return rt.dropEphemeralDatabaseClaim(ctx, d)
	}
	if rt.execRuntime != nil {
		runtime, err := rt.execRuntime("")
		if err != nil {
			return fmt.Errorf("resolve runtime: %w", err)
		}
		if err := database.New(d.DatabaseName, nil, runtime).Teardown(ctx); err != nil {
			return fmt.Errorf("remove container: %w", err)
		}
	}

	// Read again: stopping a container is slow and the name can change hands meanwhile.
	ownsVolumes, same, err := rt.reloadEphemeralDatabase(ctx, d.DatabaseName, instanceID)
	if err != nil {
		return err
	}
	if !same {
		return rt.dropEphemeralDatabaseClaim(ctx, d)
	}
	if ownsVolumes {
		if failed := rt.removeExistingVolumes(ctx, databaseVolumeNames(d.DatabaseName), true); len(failed) > 0 {
			return fmt.Errorf("remove data volumes: %v", failed)
		}
	} else {
		rt.logger.Info("api: ephemeral preview database volumes left alone", slog.String("database", d.DatabaseName))
	}

	if err := rt.databases.DeleteDesiredDatabase(ctx, d.DatabaseName); err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
		return fmt.Errorf("delete desired database: %w", err)
	}

	return rt.dropEphemeralDatabaseClaim(ctx, d)
}

// reloadEphemeralDatabase reports whether name still is the given instance (a missing row counts, nobody took it)
// and whether its volume is this copy's: not before the reconciler settled it, nor when an operator reused one.
func (rt *Router) reloadEphemeralDatabase(ctx context.Context, name, instanceID string) (ownsVolumes, same bool, err error) {
	cur, err := rt.databases.GetDesiredDatabase(ctx, name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return false, true, nil
	}
	if err != nil {
		return false, false, fmt.Errorf("reload database: %w", err)
	}
	if cur.InstanceID != instanceID {
		return false, false, nil
	}
	return cur.VolumeResolved && cur.ExistingVolume != existingVolumeReuse, true, nil
}

func (rt *Router) dropEphemeralDatabaseClaim(ctx context.Context, d store.PreviewEphemeralDatabase) error {
	if err := rt.previewEnvironments.DeletePreviewEphemeralDatabase(ctx, d.ID); err != nil && !errors.Is(err, store.ErrPreviewEphemeralDatabaseNotFound) {
		return fmt.Errorf("delete tracking row: %w", err)
	}
	return nil
}

// documentDBDefaultVersion is pinned because the registry's moving tags change the on-disk format.
const documentDBDefaultVersion = "pg17-1.2.0"

// dynamoDBDefaultVersion is pinned: the image publishes no major tag line.
const dynamoDBDefaultVersion = "3.3.2"

// errEphemeralDatabaseRefused marks a teardown refused before any container or volume was touched.
var errEphemeralDatabaseRefused = errors.New("refused")
