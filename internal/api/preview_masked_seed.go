package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/store"
)

// applyMaskedPreviewSeed seeds and masks a preview database and attaches it only afterwards.
// Adding masking rules drops an earlier unmasked copy with its data, branch databases included.
func (rt *Router) applyMaskedPreviewSeed(ctx context.Context, previewID, previewName, source string, db store.PreviewEphemeralDatabase, plan maskingPlan, created, ready bool) ([]string, error) {
	// ref: 472bbd508201
	attach := func(ctx context.Context) error {
		if !rt.attachEphemeralDatabase(ctx, previewName, db) {
			return errors.New("the masked preview database could not be attached to the preview")
		}
		rt.nudgeReconciler()
		return nil
	}
	if created {
		return rt.startMaskedSeed(ctx, previewID, source, db, plan, ready, attach)
	}
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return seedEmpty(ready, "masked preview databases are not available on this control plane")
	}
	// Read before the branch row, so a database created after the check is never removed.
	d, err := rt.databases.GetDesiredDatabase(ctx, db.DatabaseName)
	if err != nil {
		return seedEmpty(ready, "could not check whether "+db.DatabaseName+" is masked")
	}
	b, err := bs.GetDatabaseBranch(ctx, db.DatabaseName)
	switch {
	case errors.Is(err, store.ErrDatabaseBranchNotFound):
		// Copied before the rules existed: it holds original values, so it is removed.
		if cerr := rt.cleanupBranchInstance(ctx, db.DatabaseName, d.InstanceID); cerr != nil {
			rt.logger.Error("api: remove unmasked preview database failed", slog.String("error", cerr.Error()), slog.String("database", db.DatabaseName))
		}
		return seedEmpty(ready, db.DatabaseName+" was copied before masking rules existed and was removed; reopen the pull request for a masked copy")
	case err != nil:
		return seedEmpty(ready, "could not check whether "+db.DatabaseName+" is masked")
	case b.Mode == dbbranch.ModeAnonymized && b.State == dbbranch.StateReady:
		if aerr := attach(ctx); aerr != nil {
			return seedEmpty(ready, aerr.Error())
		}
		return []string{"kept the masked preview database " + db.DatabaseName}, nil
	}
	return seedEmpty(ready, db.DatabaseName+" is not a finished masked copy ("+b.State+" "+b.StateReason+")")
}

// startMaskedSeed records the copy as quarantined before any data lands, then restores and masks it.
// A failure removes the container and volume and keeps the reason. onReady runs only after success.
func (rt *Router) startMaskedSeed(ctx context.Context, previewID, source string, db store.PreviewEphemeralDatabase, plan maskingPlan, wait bool, onReady func(context.Context) error) ([]string, error) {
	bs, ok := rt.databases.(branchAPIStore)
	cs, cok := rt.databases.(dbbranch.CloneStore)
	if !ok || !cok {
		return seedEmpty(wait, "masked preview databases are not available on this control plane, nothing was copied")
	}
	d, err := rt.databases.GetDesiredDatabase(ctx, db.DatabaseName)
	if err != nil {
		return seedEmpty(wait, "could not read "+db.DatabaseName+", nothing was copied")
	}
	id, err := newBranchID()
	if err != nil {
		return seedEmpty(wait, "could not start the masked seed, nothing was copied")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	row := store.DatabaseBranch{
		ID: id, DatabaseName: db.DatabaseName, ParentName: source, RootName: plan.root, Mode: dbbranch.ModeAnonymized, Source: "backup",
		ClonePath: "dump", State: dbbranch.StateRequested, RulesetID: plan.rulesetID, RulesetVersion: plan.version,
		PreviewEnvironmentID: previewID, BranchedAt: now, CreatedBy: "preview", CreatedAt: now, UpdatedAt: now,
	}
	if err := bs.CreateDatabaseBranch(ctx, row); err != nil {
		rt.logger.Error("api: record masked preview database failed", slog.String("error", err.Error()), slog.String("database", db.DatabaseName))
		return seedEmpty(wait, "could not quarantine "+db.DatabaseName+", nothing was copied")
	}
	cloner := &dbbranch.Cloner{
		Store: cs, Fill: rt.restorePreviewBackup(source, db), Mask: rt.maskBranchCopy, Rebuild: rt.rebuildMaskedCopy,
		WaitReady: func(context.Context, string) error { return nil },
		Cleanup:   rt.branchInstanceCleanup(d.InstanceID),
		Container: databaseContainerName,
		Timeout: func(context.Context) time.Duration {
			return envDuration(envPreviewSeedTimeout, defaultPreviewSeedTimeout)
		},
		Log: rt.logger,
	}
	run := func(ctx context.Context) error {
		err := cloner.Run(ctx, row, db.Engine)
		if err == nil && onReady != nil {
			err = onReady(ctx)
		}
		if err != nil {
			reason := err.Error()
			var safe *dbmask.SafeError
			if errors.As(err, &safe) {
				reason = safe.Reason
			}
			rt.logger.Error("api: masked preview seed failed", slog.String("error", err.Error()), slog.String("database", db.DatabaseName))
			rt.markSeedFailed(db.ID, errors.New(reason))
			return fmt.Errorf("migration skipped: the masked seed of %s failed: %s", db.DatabaseName, reason)
		}
		return nil
	}
	if wait {
		if err := run(ctx); err != nil {
			return nil, err
		}
		return []string{"seeded and masked " + db.DatabaseName + " from the latest backup of " + source}, nil
	}
	go func() { _ = run(context.Background()) }() //nolint:gosec // outlives the webhook request
	return []string{"seeding and masking " + db.DatabaseName + " from the latest backup of " + source + "; it connects only after masking succeeds"}, nil
}

// restorePreviewBackup restores the newest succeeded backup of source into the quarantined copy.
func (rt *Router) restorePreviewBackup(source string, db store.PreviewEphemeralDatabase) func(context.Context, store.DatabaseBranch, string) error {
	return func(ctx context.Context, _ store.DatabaseBranch, engine string) error {
		refuse := func(why string) error { return &dbmask.SafeError{Reason: why} }
		if !dbmask.Supported(engine) {
			return refuse("masking is not available for " + engine)
		}
		if rt.databaseMasker == nil || rt.cloneRestoreRunner == nil {
			return refuse("masked seeding is not configured on this control plane")
		}
		if err := backup.CheckWorkDirSpace(); err != nil {
			return refuse("not enough free disk to seed the copy")
		}
		history, err := rt.backupHistory.ListBackupHistory(ctx, source, 25, nil)
		if err != nil {
			return fmt.Errorf("api: list seed backups of %q: %w", source, err)
		}
		for _, h := range history {
			if h.Status != store.BackupStatusSucceeded {
				continue
			}
			historyID, err := randomCloneRestoreID()
			if err != nil {
				return err
			}
			return rt.cloneRestoreRunner.RunCloneRestore(ctx, historyID, source, db.DatabaseName, h.ID, engine, databaseContainerName(db.DatabaseName), databaseControllerName(db.DatabaseName))
		}
		return refuse("no succeeded backup of " + source + " exists")
	}
}
