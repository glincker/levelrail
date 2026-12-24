package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// validBranchDatabaseStrategy leaves out shared: a branch deploy never gets a managed attachment to production.
func validBranchDatabaseStrategy(s string) bool {
	// ref: 99a034369687
	switch s {
	case store.PreviewDatabaseStrategyNone, store.PreviewDatabaseStrategyFresh, store.PreviewDatabaseStrategySeed:
		return true
	}
	return false
}

// branchDatabasePlan is what one push does about databases. live holds the
// source keys whose database already exists and belongs to this branch deploy.
type branchDatabasePlan struct {
	strategy string
	enabled  bool
	live     map[string]bool
}

// active reports whether this push must keep or create a branch database.
func (p branchDatabasePlan) active() bool { return p.strategy != store.PreviewDatabaseStrategyNone }

// planBranchDatabases reads the setting and what exists. A live database keeps
// the strategy it was created with, so a later setting change never drops its
// data and never attaches an unfinished masked copy.
func (rt *Router) planBranchDatabases(ctx context.Context, row *store.BranchDeploy) (branchDatabasePlan, error) {
	cfg, err := rt.branchDeploys.GetBranchDeploySettings(ctx, row.AppName)
	if err != nil {
		return branchDatabasePlan{}, fmt.Errorf("load branch database setting: %w", err)
	}
	plan := branchDatabasePlan{strategy: cfg.DatabaseStrategy, live: map[string]bool{}}
	if !validBranchDatabaseStrategy(plan.strategy) {
		plan.strategy = store.PreviewDatabaseStrategyNone
	}
	plan.enabled = plan.active()
	dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, row.ID)
	if err != nil {
		return branchDatabasePlan{}, fmt.Errorf("list branch databases: %w", err)
	}
	for _, d := range dbs {
		owned, oerr := rt.branchDatabaseOwned(ctx, d)
		if oerr != nil {
			return branchDatabasePlan{}, oerr
		}
		if !owned {
			continue
		}
		plan.live[d.SourceKey] = true
		if d.SourceKey == previewDatabaseSourceKey || !plan.enabled {
			plan.strategy = d.Strategy
		}
	}
	return plan, nil
}

// branchDatabaseOwned reports whether the managed database d names still is the one this feature created.
func (rt *Router) branchDatabaseOwned(ctx context.Context, d store.PreviewEphemeralDatabase) (bool, error) {
	cur, err := rt.databases.GetDesiredDatabase(ctx, d.DatabaseName)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load branch database %q: %w", d.DatabaseName, err)
	}
	return cur.InstanceID == d.InstanceID, nil
}

// provisionBranchDatabase returns the branch deploy's database for sourceKey,
// creating it when it is missing. The bool is true only for a new, empty one.
func (rt *Router) provisionBranchDatabase(ctx context.Context, branchDeployID, deployApp, sourceKey string, d spec.Database) (store.PreviewEphemeralDatabase, bool, error) {
	existing, err := rt.previewEnvironments.GetPreviewEphemeralDatabaseByPreviewAndKey(ctx, branchDeployID, sourceKey)
	switch {
	case err == nil:
		owned, oerr := rt.branchDatabaseOwned(ctx, *existing)
		if oerr != nil {
			return store.PreviewEphemeralDatabase{}, false, oerr
		}
		if owned {
			return *existing, false, rt.clearBranchDatabaseTeardown(ctx, existing)
		}
		// Its database is gone or was replaced by another one, so the claim is stale.
		if derr := rt.previewEnvironments.DeletePreviewEphemeralDatabase(ctx, existing.ID); derr != nil && !errors.Is(derr, store.ErrPreviewEphemeralDatabaseNotFound) {
			return store.PreviewEphemeralDatabase{}, false, fmt.Errorf("drop stale branch database row: %w", derr)
		}
	case !errors.Is(err, store.ErrPreviewEphemeralDatabaseNotFound):
		return store.PreviewEphemeralDatabase{}, false, fmt.Errorf("check existing branch database: %w", err)
	}

	version, err := ephemeralDatabaseVersion(d)
	if err != nil {
		return store.PreviewEphemeralDatabase{}, false, err
	}
	dbName := ephemeralDatabaseName(deployApp, sourceKey)
	if err := rt.refuseExistingDatabaseVolume(ctx, dbName); err != nil {
		return store.PreviewEphemeralDatabase{}, false, err
	}
	id, err := store.NewBranchDeployDatabaseID()
	if err != nil {
		return store.PreviewEphemeralDatabase{}, false, err
	}
	strategy := store.PreviewDatabaseStrategyFresh
	if d.SeedFrom == spec.SeedFromLatest {
		strategy = store.PreviewDatabaseStrategySeed
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	p, err := rt.branchDeploys.CreateBranchDeployDatabase(ctx, store.PreviewEphemeralDatabase{
		ID: id, PreviewEnvironmentID: branchDeployID, DatabaseName: dbName, SourceKey: sourceKey,
		Engine: d.Engine, Version: version, Status: store.PreviewEphemeralDatabaseStatusProvisioned, Strategy: strategy, CreatedAt: now, UpdatedAt: now,
	})
	if errors.Is(err, store.ErrDatabaseExists) {
		// A concurrent push of the same branch may have won; anyone else's database stays untouched.
		if won, gerr := rt.previewEnvironments.GetPreviewEphemeralDatabaseByPreviewAndKey(ctx, branchDeployID, sourceKey); gerr == nil {
			return *won, false, nil
		}
	}
	return p, err == nil, err
}

// clearBranchDatabaseTeardown takes back a failed teardown once the branch is in use again, so the sweep leaves it alone.
func (rt *Router) clearBranchDatabaseTeardown(ctx context.Context, d *store.PreviewEphemeralDatabase) error {
	if d.Status != store.PreviewEphemeralDatabaseStatusTeardownFailed {
		return nil
	}
	// Pull request copies record no instance, only branch copies can tell a reused name apart.
	owned, err := d.InstanceID == "", error(nil)
	if !owned {
		if owned, err = rt.branchDatabaseOwned(ctx, *d); err != nil {
			return err
		}
	}
	if owned {
		// The teardown suspended it.
		if err := rt.databases.UpdateDatabaseSuspended(ctx, d.DatabaseName, false); err != nil && !errors.Is(err, store.ErrDatabaseNotFound) {
			return fmt.Errorf("resume branch database: %w", err)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEphemeralDatabaseStatus(ctx, d.ID, store.PreviewEphemeralDatabaseStatusProvisioned, "", now); err != nil {
		return fmt.Errorf("reset branch database status: %w", err)
	}
	return nil
}

// clearBranchTeardowns takes back every failed teardown of a branch deploy that is pushed again.
func (rt *Router) clearBranchTeardowns(ctx context.Context, branchDeployID string) error {
	dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, branchDeployID)
	if err != nil {
		return fmt.Errorf("list branch databases: %w", err)
	}
	for i := range dbs {
		if err := rt.clearBranchDatabaseTeardown(ctx, &dbs[i]); err != nil {
			return err
		}
	}
	return nil
}

// applyBranchDatabases gives the deployed branch its own database through the
// preview strategy code, then runs the app's preview migration against it.
func (rt *Router) applyBranchDatabases(ctx context.Context, row *store.BranchDeploy, gs store.GitSource, policy store.PreviewAppSettings, plan branchDatabasePlan) ([]string, error) {
	if !plan.active() {
		return nil, nil
	}
	if len(gs.Services) > 0 || len(gs.Databases) > 0 {
		return rt.applyBranchSpecDatabases(ctx, row, gs, plan), nil
	}
	policy.DatabaseStrategy = plan.strategy
	owner := &store.PreviewEnvironment{ID: row.ID}
	notes, created, err := rt.applyPreviewDatabaseStrategyReady(ctx, owner, row.AppName, row.DeployAppID, gs, policy, policy.MigrateCommand != "")
	if err == nil {
		err = rt.checkPreviewMigrateEnv(ctx, row.AppName, row.DeployAppID, gs, previewEnvVars{Branch: row.Branch, Policy: policy})
	}
	if err == nil {
		var note string
		if note, err = rt.runPreviewMigrate(ctx, row.DeployAppID, policy, false); note != "" {
			notes = append(notes, note)
		}
	}
	if err != nil && created {
		// Only a database this push created goes: one that held data before stays.
		rt.teardownPreviewEphemeralDatabases(ctx, row.ID)
		if cerr := rt.apps.UpdateServiceDatabaseAttachment(ctx, row.DeployAppID, nil); cerr != nil {
			rt.logger.Error("api: clear branch database attachment failed", slog.String("error", cerr.Error()), slog.String("deploy_app", row.DeployAppID))
		}
	}
	return notes, err
}

// applyBranchSpecDatabases handles app.yaml databases marked ephemeralInPreviews.
// A backup is copied only when the branch setting itself says seed.
func (rt *Router) applyBranchSpecDatabases(ctx context.Context, row *store.BranchDeploy, gs store.GitSource, plan branchDatabasePlan) []string {
	wanted := map[string]spec.Database{}
	for key, d := range gs.Databases {
		if !d.EphemeralInPreviews || (!plan.enabled && !plan.live[key]) {
			continue
		}
		if plan.strategy != store.PreviewDatabaseStrategySeed {
			d.SeedFrom = ""
		}
		wanted[key] = d
	}
	if len(wanted) == 0 {
		return []string{"no branch database was created: mark a database with ephemeralInPreviews in app.yaml"}
	}
	provisioned, notes := rt.provisionEphemeralDatabases(ctx, row.AppName, row.ID, row.DeployAppID, wanted)
	if len(provisioned) < len(wanted) {
		notes = append(notes, fmt.Sprintf("%d of %d branch databases could not be created", len(wanted)-len(provisioned), len(wanted)))
	}
	if len(gs.Services) == 0 && len(provisioned) == 1 {
		rt.attachEphemeralDatabase(ctx, row.DeployAppID, provisioned[0])
	}
	return notes
}

// seedOnly adds the not-created result to a seeding outcome.
func seedOnly(notes []string, err error) ([]string, bool, error) { return notes, false, err }

// branchTeardownPending reports a removal that already started and left a
// database behind, which the sweep retries without waiting for the idle TTL.
func (rt *Router) branchTeardownPending(ctx context.Context, row store.BranchDeploy) bool {
	if row.Status != store.BranchDeployFailed {
		return false
	}
	dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, row.ID)
	if err != nil {
		rt.logger.Error("api: sweep branch deploys: list databases failed", slog.String("error", err.Error()), slog.String("branch_deploy_id", row.ID))
		return false
	}
	for _, d := range dbs {
		if d.Status == store.PreviewEphemeralDatabaseStatusTeardownFailed {
			return true
		}
	}
	return false
}
