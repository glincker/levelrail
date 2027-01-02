package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const previewDatabaseSourceKey = "preview"

// finishPreviewExposure runs the steps that make a freshly deployed preview
// reachable and safe: DNS record, search visibility, basic auth gate and idle
// sleep. Failures become notes, except a requested basic auth gate that cannot
// be applied: that returns an error so the caller does not publish the preview.
func (rt *Router) finishPreviewExposure(ctx context.Context, appName, previewName, domain string, s store.PreviewAppSettings) ([]string, error) {
	var notes []string
	if domain != "" {
		res := rt.previewDNS(ctx, previewName, domain)
		if res.DNS == dnsResultError {
			rt.logger.Warn("api: preview dns record failed", slog.String("domain", domain), slog.String("message", res.Message))
			notes = append(notes, "the DNS record could not be created: "+res.Message)
		}
	}
	secNotes, err := rt.secureReachablePreview(ctx, appName, domain, s)
	notes = append(notes, secNotes...)
	if err != nil {
		return notes, err
	}
	notes = append(notes, rt.ensurePreviewMail(ctx, appName, previewName, domain, s)...)
	rt.sleepIdlePreview(ctx, previewName, s)
	notes = append(notes, rt.setupFunctionPreview(ctx, appName, previewName)...)
	return notes, nil
}

// applyPreviewDatabaseStrategy connects a single-service preview to its
// database according to the app's strategy. none attaches nothing (the safe
// default), shared attaches the production database, fresh provisions an empty
// instance of the same engine, and seed restores the latest backup of the
// named seed database into one. Multi-service previews and app.yaml databases
// keep their own declarative path (ephemeralInPreviews, isolatedInPreviews).
func (rt *Router) applyPreviewDatabaseStrategy(ctx context.Context, preview *store.PreviewEnvironment, appName, previewName string, gs store.GitSource, s store.PreviewAppSettings) []string {
	notes, _, _ := rt.applyPreviewDatabaseStrategyReady(ctx, preview, appName, previewName, gs, s, false)
	return notes
}

// applyPreviewDatabaseStrategyReady is applyPreviewDatabaseStrategy with an
// optional readiness mode for the migrate step: the seed restore runs to
// completion before returning, and any step that would leave the database
// missing, unattached or empty becomes an error instead of a note. The bool
// is true when this call created the preview database, so only that one may
// be torn down on failure.
func (rt *Router) applyPreviewDatabaseStrategyReady(ctx context.Context, preview *store.PreviewEnvironment, appName, previewName string, gs store.GitSource, s store.PreviewAppSettings, ready bool) ([]string, bool, error) {
	// First, so no skip below can leave a preview on production's database.
	if err := rt.dropInheritedDatabase(ctx, appName, previewName, s.DatabaseStrategy); err != nil {
		rt.logger.Error("api: detach production database from preview failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		return nil, false, errors.New("the production database could not be disconnected from the preview")
	}
	if len(gs.Services) > 0 || len(gs.Databases) > 0 || gs.ComposePath != "" {
		return nil, false, nil
	}
	switch s.DatabaseStrategy {
	case store.PreviewDatabaseStrategyShared, store.PreviewDatabaseStrategyFresh, store.PreviewDatabaseStrategySeed:
	default:
		return nil, false, nil
	}
	prod, err := rt.apps.GetDesiredService(ctx, appName)
	if err != nil || prod.DatabaseAttachment == nil {
		return strategySkippedNew(ready, "database strategy "+s.DatabaseStrategy+" skipped: the app has no database attached")
	}
	att := *prod.DatabaseAttachment

	if s.DatabaseStrategy == store.PreviewDatabaseStrategyShared {
		if err := rt.attachSharedPreviewDatabase(ctx, previewName, att); err != nil {
			rt.logger.Error("api: attach shared preview database failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
			return strategySkippedNew(ready, "could not attach the shared database")
		}
		return []string{"connected to the production database " + att.DatabaseName + " (shared strategy)"}, false, nil
	}

	source := att.DatabaseName
	if s.DatabaseStrategy == store.PreviewDatabaseStrategySeed && s.SeedDatabase != "" {
		source = s.SeedDatabase
	}
	granted := s.DatabaseStrategy != store.PreviewDatabaseStrategySeed || rt.seedSourceAllowed(ctx, appName, source)
	if !granted && !rt.previewDatabaseExists(ctx, preview.ID) {
		return strategySkippedNew(ready, seedRefusedMessage(source)+", no preview database was created")
	}
	src, err := rt.databases.GetDesiredDatabase(ctx, source)
	if err != nil {
		rt.logger.Error("api: preview database source not found", slog.String("error", err.Error()), slog.String("database", source))
		return strategySkippedNew(ready, "database "+source+" was not found, no preview database was created")
	}
	if s.DatabaseStrategy == store.PreviewDatabaseStrategySeed && s.SeedMaskProfile != "" {
		// Fail closed before any container exists: a required mask with no rules never copies raw rows.
		if p, perr := rt.maskingPlanFor(ctx, source); perr != nil || p == nil {
			return strategySkippedNew(ready, "database "+source+" has no masking rules, so the masked seed was not started and no preview database was created")
		}
	}
	want := spec.Database{Engine: src.Engine, Version: src.Version}
	if s.DatabaseStrategy == store.PreviewDatabaseStrategySeed {
		want.SeedFrom = spec.SeedFromLatest
	}
	db, created, err := rt.provisionOneEphemeralDatabase(ctx, preview.ID, previewName, previewDatabaseSourceKey, want)
	if errors.Is(err, store.ErrDatabaseExists) {
		return strategySkippedNew(ready, "a database named "+ephemeralDatabaseName(previewName, previewDatabaseSourceKey)+" already exists and was not created here, no database was created")
	}
	if errors.Is(err, errDatabaseVolumeExists) {
		return strategySkippedNew(ready, err.Error()+", it was not created here, no database was created")
	}
	if err != nil {
		rt.logger.Error("api: provision preview database failed", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		return strategySkippedNew(ready, "could not create the preview database")
	}
	if created && !granted {
		// The earlier copy vanished since the check, so this one is new and needs the grant after all.
		return nil, created, errors.New(seedRefusedMessage(source))
	}
	var plan *maskingPlan
	if s.DatabaseStrategy != store.PreviewDatabaseStrategyFresh {
		var err error
		if plan, err = rt.maskingPlanFor(ctx, source); err != nil {
			rt.logger.Error("api: read preview masking rules failed", slog.String("error", err.Error()), slog.String("database", source))
			return nil, created, errors.New("preview database not seeded: the masking rules of " + source + " could not be read")
		}
		if plan != nil {
			notes, err := rt.applyMaskedPreviewSeed(ctx, preview.ID, previewName, source, db, *plan, created, ready)
			return notes, created, err
		}
	}
	if !created && store.IsBranchDeployID(preview.ID) {
		// The masking rules may have been deleted since, but the copy can still hold original values.
		if bad, merr := rt.unfinishedMaskedCopy(ctx, db.DatabaseName); merr != nil || bad {
			return seedOnly(seedEmpty(ready, db.DatabaseName+" is not a finished masked copy, it was not connected"))
		}
	}
	attached := rt.attachEphemeralDatabase(ctx, previewName, db)
	if ready && !attached {
		return nil, created, errors.New("migration skipped: the preview database could not be attached to the preview")
	}
	if s.DatabaseStrategy == store.PreviewDatabaseStrategyFresh {
		if ready {
			if err := rt.waitFreshPreviewDatabase(ctx, s, db, src.Engine); err != nil {
				return nil, created, err
			}
		}
		if !created && store.IsBranchDeployID(preview.ID) {
			return []string{"kept the branch database " + db.DatabaseName}, false, nil
		}
		return []string{"empty " + src.Engine + " database " + db.DatabaseName + " created for this preview"}, created, nil
	}
	if !created && store.IsBranchDeployID(preview.ID) {
		// A branch database outlives a push, so its data is never replaced by a later backup.
		return []string{"kept the branch database " + db.DatabaseName}, false, nil
	}
	if !granted {
		return seedOnly(seedEmpty(ready, seedRefusedMessage(source)+", "+db.DatabaseName+" keeps its current data"))
	}
	notes, seedErr := rt.seedPreviewFromPlan(ctx, source, db, src.Engine, ready, plan)
	return notes, created, seedErr
}

// previewDatabaseExists reports whether the preview already has its own database, so nothing new is copied. Any doubt says no.
func (rt *Router) previewDatabaseExists(ctx context.Context, previewID string) bool {
	d, err := rt.previewEnvironments.GetPreviewEphemeralDatabaseByPreviewAndKey(ctx, previewID, previewDatabaseSourceKey)
	if err != nil {
		return false
	}
	if !store.IsBranchDeployID(previewID) {
		return true
	}
	owned, err := rt.branchDatabaseOwned(ctx, *d)
	return err == nil && owned
}

// dropInheritedDatabase disconnects a preview from the production database unless the shared strategy still applies.
// An attachment to any other database was made by hand and stays.
func (rt *Router) dropInheritedDatabase(ctx context.Context, appName, previewName, strategy string) error {
	cur, err := rt.apps.GetDesiredService(ctx, previewName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load preview app: %w", err)
	}
	if cur.DatabaseAttachment == nil {
		return nil
	}
	prod, err := rt.apps.GetDesiredService(ctx, appName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load production app: %w", err)
	}
	attached := cur.DatabaseAttachment.DatabaseName
	if strategy == store.PreviewDatabaseStrategyShared {
		// Shared mirrors production, so it ends when production has no database.
		if prod.DatabaseAttachment != nil || attached == ephemeralDatabaseName(previewName, previewDatabaseSourceKey) {
			return nil
		}
	} else if prod.DatabaseAttachment == nil || prod.DatabaseAttachment.DatabaseName != attached {
		return nil
	}
	if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, previewName, nil); err != nil {
		return fmt.Errorf("clear attachment: %w", err)
	}
	return rt.apps.RestartService(ctx, previewName)
}

// strategySkippedNew is strategySkipped for returns that created no database.
func strategySkippedNew(ready bool, msg string) ([]string, bool, error) {
	notes, err := strategySkipped(ready, msg)
	return notes, false, err
}

// strategySkipped is a note normally, but an error when a migration needs
// the database the strategy failed to provide.
func strategySkipped(ready bool, msg string) ([]string, error) {
	if ready {
		return nil, errors.New("migration skipped: " + msg)
	}
	return []string{msg}, nil
}

const (
	envPreviewSeedTimeout     = "APP_PREVIEW_SEED_TIMEOUT"
	defaultPreviewSeedTimeout = 30 * time.Minute
)

// markSeedFailed records on the preview database row why seeding stopped, so
// the preview stops reading as "seeding" forever.
func (rt *Router) markSeedFailed(id string, cause error) {
	if rt.previewEnvironments == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEphemeralDatabaseStatus(ctx, id, store.PreviewEphemeralDatabaseStatusSeedFailed, cause.Error(), now); err != nil {
		rt.logger.Error("api: record preview seed failure failed", slog.String("error", err.Error()), slog.String("database_id", id))
	}
}

// seedPreviewDatabase restores the newest succeeded backup of source into the
// preview's database in the background. With no usable backup or restore
// runner the preview keeps its empty database and says so.
func (rt *Router) seedPreviewDatabase(ctx context.Context, source string, db store.PreviewEphemeralDatabase, engine string, wait bool) ([]string, error) {
	plan, err := rt.maskingPlanFor(ctx, source)
	if err != nil {
		rt.logger.Error("api: read preview masking rules failed", slog.String("error", err.Error()), slog.String("database", source))
		return seedEmpty(wait, "the masking rules of "+source+" could not be read, the preview database is empty")
	}
	return rt.seedPreviewFromPlan(ctx, source, db, engine, wait, plan)
}

// seedPreviewFromPlan seeds with the masking decision the caller already made, so it cannot change midway.
func (rt *Router) seedPreviewFromPlan(ctx context.Context, source string, db store.PreviewEphemeralDatabase, engine string, wait bool, plan *maskingPlan) ([]string, error) {
	if plan != nil {
		return rt.startMaskedSeed(ctx, db.PreviewEnvironmentID, source, db, *plan, wait, nil)
	}
	if rt.cloneRestoreRunner == nil {
		return seedEmpty(wait, "seed restore is not configured on this control plane, the preview database is empty")
	}
	if err := backup.CheckWorkDirSpace(); err != nil {
		return seedEmpty(wait, "not enough free disk to seed "+db.DatabaseName+" from "+source+", the preview database is empty")
	}
	history, err := rt.backupHistory.ListBackupHistory(ctx, source, 25, nil)
	if err != nil {
		rt.logger.Error("api: list seed backups failed", slog.String("error", err.Error()), slog.String("database", source))
		return seedEmpty(wait, "could not read backups of "+source+", the preview database is empty")
	}
	backupID := ""
	for _, h := range history {
		if h.Status == store.BackupStatusSucceeded {
			backupID = h.ID
			break
		}
	}
	if backupID == "" {
		return seedEmpty(wait, "no succeeded backup of "+source+" exists, the preview database is empty")
	}
	historyID, err := randomCloneRestoreID()
	if err != nil {
		return seedEmpty(wait, "could not start the seed restore, the preview database is empty")
	}
	container, controller := databaseContainerName(db.DatabaseName), databaseControllerName(db.DatabaseName)
	seedTimeout := envDuration(envPreviewSeedTimeout, defaultPreviewSeedTimeout)
	note := "seeding " + db.DatabaseName + " from the latest backup of " + source
	if wait {
		// The migration must see the restored data, so the restore finishes first.
		seedCtx, cancel := context.WithTimeout(ctx, seedTimeout)
		defer cancel()
		if err := rt.cloneRestoreRunner.RunCloneRestore(seedCtx, historyID, source, db.DatabaseName, backupID, engine, container, controller); err != nil {
			rt.logger.Error("api: preview seed restore failed", slog.String("error", err.Error()), slog.String("database", db.DatabaseName), slog.String("seed", source))
			rt.markSeedFailed(db.ID, err)
			return nil, errors.New("migration skipped: the seed restore of " + db.DatabaseName + " failed")
		}
		return []string{"seeded " + db.DatabaseName + " from the latest backup of " + source}, nil
	}
	go func() { //nolint:gosec // outlives the webhook request: the restore waits for the new database to come up
		seedCtx, cancel := context.WithTimeout(context.Background(), seedTimeout)
		defer cancel()
		defer safego.RecoverThen("preview seed restore", func() { rt.markSeedFailed(db.ID, errors.New(panicRunMessage)) })
		if err := rt.cloneRestoreRunner.RunCloneRestore(seedCtx, historyID, source, db.DatabaseName, backupID, engine, container, controller); err != nil {
			rt.logger.Error("api: preview seed restore failed", slog.String("error", err.Error()), slog.String("database", db.DatabaseName), slog.String("seed", source))
			rt.markSeedFailed(db.ID, err)
		}
	}()
	return []string{note}, nil
}

// seedEmpty is the note for a seed that could not start (the preview keeps an
// empty database), or an error when a migration must not run on that.
func seedEmpty(wait bool, msg string) ([]string, error) {
	if wait {
		return nil, errors.New("migration skipped: " + msg)
	}
	return []string{msg}, nil
}

// attachSharedPreviewDatabase restarts on a change, so a new preview gets the
// variable and never starts out marked as needing a restart.
func (rt *Router) attachSharedPreviewDatabase(ctx context.Context, previewName string, att store.DatabaseAttachment) error {
	cur, err := rt.apps.GetDesiredService(ctx, previewName)
	if err != nil {
		return fmt.Errorf("load preview app: %w", err)
	}
	if a := cur.DatabaseAttachment; a != nil && a.DatabaseName == att.DatabaseName && a.EnvVar == att.EnvVar && a.Field == att.Field {
		return nil
	}
	if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, previewName, &att); err != nil {
		return err
	}
	return rt.apps.RestartService(ctx, previewName)
}
