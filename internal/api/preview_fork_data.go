package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploycontext"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Fork code is untrusted and could print whatever it can read, so no opt-in gives it production data.
const (
	forkSharedDatabaseNote = "fork pull request: the production database is never shared with a fork preview"
	forkSeedDatabaseNote   = "fork pull request: production data is never copied into a fork preview, its database starts empty"
	forkUpgradeStopReason  = "stopped by an upgrade: redeploy or push a commit"

	// forkDatabaseReason marks a database created empty for a fork. Any other copy may hold production data.
	forkDatabaseReason = "created empty for a fork pull request"

	// forkSecuredLabel marks a service saved by a deploy that applied every fork limit.
	forkSecuredLabel = spec.ReservedLabelPrefix + "fork-secured"
)

// forkSafePreviewPolicy rewrites the database strategy of a fork preview and says why.
func forkSafePreviewPolicy(fork bool, s store.PreviewAppSettings) (store.PreviewAppSettings, []string) {
	// ref: 70f715cccc5c
	if !fork {
		return s, nil
	}
	switch s.DatabaseStrategy {
	case store.PreviewDatabaseStrategyShared:
		s.DatabaseStrategy = store.PreviewDatabaseStrategyNone
		return s, []string{forkSharedDatabaseNote}
	case store.PreviewDatabaseStrategySeed:
		s.DatabaseStrategy = store.PreviewDatabaseStrategyFresh
		s.SeedDatabase, s.SeedMaskProfile = "", ""
		return s, []string{forkSeedDatabaseNote}
	}
	return s, nil
}

// forkSafeDatabases drops app.yaml seeding for a fork preview, and the isolated
// credentials that would sit on a production database.
func forkSafeDatabases(fork bool, databases map[string]spec.Database) map[string]spec.Database {
	if !fork {
		return databases
	}
	out := make(map[string]spec.Database, len(databases))
	for key, d := range databases {
		d.SeedFrom = ""
		d.IsolatedInPreviews = false
		out[key] = d
	}
	return out
}

// configBranch is the branch that selects per-branch settings. A fork names its own branch, so it selects none.
func (v previewEnvVars) configBranch() string {
	if v.Fork {
		return ""
	}
	return v.Branch
}

// usableContexts drops the per-branch contexts when no branch may select one, since "*" also matches an empty name.
func (v previewEnvVars) usableContexts(all map[string]deploycontext.Config) map[string]deploycontext.Config {
	if v.configBranch() != "" {
		return all
	}
	out := maps.Clone(all)
	maps.DeleteFunc(out, func(name string, _ deploycontext.Config) bool {
		_, perBranch := deploycontext.BranchPattern(name)
		return perBranch
	})
	return out
}

// checkForkPreviewEnv runs before anything is saved, so no container ever starts with env that could
// reach production's database. explicit is what an operator set for previews on purpose.
func (rt *Router) checkForkPreviewEnv(ctx context.Context, appName, serviceName string, svc spec.Service, explicit map[string]spec.EnvVar) error {
	desired, err := deploy.ToDesiredService(serviceName, svc.Build.Image, svc)
	if err != nil {
		return fmt.Errorf("check fork preview env: %w", err)
	}
	desired.EnvironmentID = previewTierEnvironmentID(appName)
	if err := rt.checkPreviewEnvValues(ctx, desired, "", explicit); err != nil {
		return fmt.Errorf("fork preview not deployed: %w", err)
	}
	return nil
}

// startForkPreviewCleanup stops and detaches before it returns, so no container starts with what an
// earlier version gave it. Removing the databases waits on Docker and must not hold up the start.
func (rt *Router) startForkPreviewCleanup(ctx context.Context) {
	if err := rt.eachForkPreview(ctx, rt.disconnectForkPreview); err != nil {
		rt.logger.Error("api: disconnect fork previews failed", slog.String("error", err.Error()))
	}
	rt.previewDeploys.Add(1)
	go func() {
		defer rt.previewDeploys.Done()
		if err := rt.eachForkPreview(ctx, rt.secureForkPreview); err != nil {
			rt.logger.Error("api: fork preview cleanup failed, the preview sweep retries it", slog.String("error", err.Error()))
		}
	}()
}

// eachForkPreview skips a busy preview, whose deploy or teardown does the same work, and one that
// changed since it was listed, which the next sweep sees again.
func (rt *Router) eachForkPreview(ctx context.Context, step func(context.Context, store.PreviewEnvironment) error) error {
	all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return fmt.Errorf("list previews: %w", err)
	}
	var errs []error
	for _, p := range all {
		if !p.IsFork {
			continue
		}
		unlock, ok := rt.previewDeployLocks.tryLock(p.PreviewAppID)
		if !ok {
			continue
		}
		cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
		if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
			err = nil
		} else if err == nil && *cur == p {
			err = step(ctx, p)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("preview %q: %w", p.PreviewAppID, err))
		}
		unlock()
	}
	return errors.Join(errs...)
}

// disconnectForkPreview needs no Docker, so it can run before containers start.
func (rt *Router) disconnectForkPreview(ctx context.Context, p store.PreviewEnvironment) error {
	found, stopped, err := rt.stopUnsecuredFork(ctx, p)
	if err != nil {
		return err
	}
	if err := rt.detachForkPreview(ctx, p); err != nil {
		return err
	}
	if found {
		// The note is cosmetic, so it never fails the disconnect. The next pass tries again.
		if err := rt.recordForkUpgradeStop(ctx, p, stopped); err != nil {
			rt.logger.Warn("api: fork preview stop reason not saved", slog.String("error", err.Error()), slog.String("preview_id", p.ID))
		}
	}
	return nil
}

// stopUnsecuredFork stops what an earlier version deployed, whose env and secrets were never checked.
// The records stay and the next deploy of the preview starts it again. found says it has such services,
// stopped that this call took one down, asleep ones included.
func (rt *Router) stopUnsecuredFork(ctx context.Context, p store.PreviewEnvironment) (found, stopped bool, err error) {
	services, err := rt.unsecuredForkServices(ctx, p)
	if err != nil {
		return false, false, err
	}
	for _, svc := range services {
		if !svc.Suspended {
			if err := rt.apps.UpdateServiceSuspended(ctx, svc.Name, true); err != nil {
				return false, false, fmt.Errorf("stop %q: %w", svc.Name, err)
			}
			stopped = true
			rt.logger.Info("api: fork preview stopped until its next deploy", slog.String("service", svc.Name))
		}
		// A sleeping one would start again on its next request.
		sleep, err := rt.appSleep.GetAppSleep(ctx, svc.Name)
		if err != nil {
			return false, false, fmt.Errorf("load sleep state of %q: %w", svc.Name, err)
		}
		stopped = stopped || sleep.Sleeping
		if err := rt.endSleepOnHandStop(ctx, svc.Name); err != nil {
			return false, false, fmt.Errorf("end sleep of %q: %w", svc.Name, err)
		}
		if svc.EnvironmentID == "" {
			continue
		}
		if err := rt.environments.SetServiceEnvironment(ctx, svc.Name, ""); err != nil {
			return false, false, fmt.Errorf("untag %q: %w", svc.Name, err)
		}
	}
	return len(services) > 0, stopped, nil
}

// recordForkUpgradeStop shows why the preview is down. UpdatedAt is kept, so its expiry does not move.
// A failed deploy keeps its own reason unless this pass stopped something.
func (rt *Router) recordForkUpgradeStop(ctx context.Context, p store.PreviewEnvironment, stopped bool) error {
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
	if err != nil {
		return fmt.Errorf("load preview: %w", err)
	}
	if cur.StatusReason == forkUpgradeStopReason || (!stopped && cur.Status == store.PreviewStatusFailed) {
		return nil
	}
	cur.StatusReason = forkUpgradeStopReason
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *cur); err != nil {
		return fmt.Errorf("record why the preview stopped: %w", err)
	}
	return nil
}

// unsecuredForkServices lists the preview's services that no deploy with the fork limits has saved.
func (rt *Router) unsecuredForkServices(ctx context.Context, p store.PreviewEnvironment) ([]store.DesiredService, error) {
	services, err := rt.forkPreviewServices(ctx, p)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(withoutPreviewMail(services), func(s store.DesiredService) bool {
		return s.Labels[forkSecuredLabel] != ""
	}), nil
}

// startSecuredForkServices starts the held services that the deploy replaced. The rest stay stopped.
func (rt *Router) startSecuredForkServices(ctx context.Context, held []store.DesiredService) error {
	for _, h := range held {
		svc, err := rt.apps.GetDesiredService(ctx, h.Name)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("load %q: %w", h.Name, err)
		}
		if svc.Labels[forkSecuredLabel] == "" {
			continue
		}
		if err := rt.apps.UpdateServiceSuspended(ctx, h.Name, false); err != nil {
			return fmt.Errorf("start %q: %w", h.Name, err)
		}
	}
	return nil
}

// secureForkPreview leaves a fork preview with only databases created empty for it. The caller holds its deploy lock.
func (rt *Router) secureForkPreview(ctx context.Context, p store.PreviewEnvironment) error {
	if err := rt.disconnectForkPreview(ctx, p); err != nil {
		return err
	}
	_, unsafe, err := rt.forkDatabases(ctx, p.ID)
	if err != nil {
		return err
	}
	left := rt.teardownEphemeralDatabases(ctx, unsafe)
	left = append(left, rt.teardownPreviewDatabaseIsolations(ctx, p.ID)...)
	if len(left) > 0 {
		return fmt.Errorf("could not remove %s", strings.Join(left, ", "))
	}
	return nil
}

// forkDatabases splits the preview's own databases into the names created empty for the fork and the rest.
func (rt *Router) forkDatabases(ctx context.Context, previewID string) (safe map[string]bool, unsafe []store.PreviewEphemeralDatabase, err error) {
	dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, previewID)
	if err != nil {
		return nil, nil, fmt.Errorf("list preview databases: %w", err)
	}
	safe = map[string]bool{}
	for _, d := range dbs {
		if d.Status == store.PreviewEphemeralDatabaseStatusProvisioned && d.StatusReason == forkDatabaseReason {
			safe[d.DatabaseName] = true
		} else {
			unsafe = append(unsafe, d)
		}
	}
	return safe, unsafe, nil
}

// markForkDatabases runs after secureForkPreview and the deploy, so every database left was created empty.
// One that cannot be marked is replaced on the next push.
func (rt *Router) markForkDatabases(ctx context.Context, previewID string) {
	_, unmarked, err := rt.forkDatabases(ctx, previewID)
	if err != nil {
		rt.logger.Error("api: mark fork preview databases failed", slog.String("error", err.Error()), slog.String("preview_id", previewID))
		return
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, d := range unmarked {
		if d.Status != store.PreviewEphemeralDatabaseStatusProvisioned {
			continue
		}
		if err := rt.previewEnvironments.UpdatePreviewEphemeralDatabaseStatus(ctx, d.ID, d.Status, forkDatabaseReason, now); err != nil {
			rt.logger.Error("api: mark fork preview database failed", slog.String("error", err.Error()), slog.String("database", d.DatabaseName))
		}
	}
}

// detachForkPreview drops every database connection that is not to a database created empty for this fork.
func (rt *Router) detachForkPreview(ctx context.Context, p store.PreviewEnvironment) error {
	safe, _, err := rt.forkDatabases(ctx, p.ID)
	if err != nil {
		return err
	}
	services, err := rt.forkPreviewServices(ctx, p)
	if err != nil {
		return err
	}
	for _, svc := range services {
		// A detach whose restart failed leaves the latch set, so the restart is tried again.
		changed := svc.EnvDirty && !svc.Suspended
		if a := svc.DatabaseAttachment; a != nil && !safe[a.DatabaseName] {
			if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, svc.Name, nil); err != nil {
				return fmt.Errorf("detach database from %q: %w", svc.Name, err)
			}
			changed = true
		}
		for key, ref := range svc.DatabaseEnv {
			if safe[ref.Database] {
				continue
			}
			if err := rt.apps.SetServiceDatabaseEnvVar(ctx, svc.Name, key, nil); err != nil {
				return fmt.Errorf("unlink database from %q: %w", svc.Name, err)
			}
			changed = true
		}
		if !changed {
			continue
		}
		if err := rt.apps.RestartService(ctx, svc.Name); err != nil {
			return fmt.Errorf("restart %q: %w", svc.Name, err)
		}
		rt.logger.Info("api: fork preview restarted without other databases", slog.String("service", svc.Name))
	}
	return nil
}

// untagForkPreview takes an earlier deploy's services out of the preview environment, whose variables they would get.
func (rt *Router) untagForkPreview(ctx context.Context, p store.PreviewEnvironment) error {
	services, err := rt.forkPreviewServices(ctx, p)
	if err != nil {
		return err
	}
	for _, svc := range services {
		if svc.EnvironmentID == "" {
			continue
		}
		if err := rt.environments.SetServiceEnvironment(ctx, svc.Name, ""); err != nil {
			return fmt.Errorf("untag %q: %w", svc.Name, err)
		}
	}
	return nil
}

// forkPreviewServices is what the preview deployed. An app that only has the preview's name is never returned.
func (rt *Router) forkPreviewServices(ctx context.Context, p store.PreviewEnvironment) ([]store.DesiredService, error) {
	if p.Status == store.PreviewStatusAwaitingApproval {
		return nil, nil
	}
	foreign, unclear, err := rt.previewNameIsForeign(ctx, p)
	if err != nil {
		return nil, err
	}
	if unclear {
		return nil, fmt.Errorf("%q is not clearly part of this preview", p.PreviewAppID)
	}
	if foreign {
		return nil, nil
	}
	services, err := rt.appGroups.ListServicesByApp(ctx, p.PreviewAppID)
	if err != nil {
		return nil, fmt.Errorf("list preview services: %w", err)
	}
	if len(services) > 0 {
		return services, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, p.PreviewAppID)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load preview service: %w", err)
	}
	return []store.DesiredService{*svc}, nil
}
