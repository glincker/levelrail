package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const previewWorkersSharedQueueWarning = "shared queues and other external services are not isolated from production"

// previewWorkersSupported reports whether the app's previews can have their own database at all:
// stacks, multi-service and static previews ignore the database strategy.
func previewWorkersSupported(gs store.GitSource) bool {
	// ref: 45610bd214c6
	return len(gs.Services) == 0 && len(gs.Databases) == 0 && gs.ComposePath == "" && !isStaticPreviewSource(gs)
}

// previewHasFreshDatabase leaves seed out: a copy, also a half restored one, can hold production jobs.
func previewHasFreshDatabase(s store.PreviewAppSettings) bool {
	return s.DatabaseStrategy == store.PreviewDatabaseStrategyFresh
}

// applyPreviewWorkersField validates the resulting policy, so a later strategy change cannot leave workers on.
func applyPreviewWorkersField(gs store.GitSource, s *store.PreviewAppSettings, req setPreviewPolicyRequest) string {
	if req.RunWorkers != nil {
		s.RunWorkers = *req.RunWorkers
	}
	switch {
	case !s.RunWorkers:
		return ""
	case !previewWorkersSupported(gs):
		return "run_workers is only available for single service apps, turn it off"
	case !previewHasFreshDatabase(*s):
		return "run_workers needs database_strategy fresh, so workers never run jobs copied from production"
	}
	return ""
}

// previewWorkerSpec is the processes block of a single service pull request preview. It is empty, which
// removes stored workers, unless workers may run. The deploy always starts them at zero replicas.
// Release and web entries are never copied, and workers take the preview's clamped resources.
func (rt *Router) previewWorkerSpec(ctx context.Context, appName string, gs store.GitSource, vars previewEnvVars) (map[string]spec.Process, error) {
	ps, ok := rt.apps.(processAPIStore)
	if !ok {
		return nil, nil
	}
	out := map[string]spec.Process{}
	if !vars.Policy.RunWorkers || vars.Fork || !previewWorkersSupported(gs) || !previewHasFreshDatabase(vars.Policy) {
		return out, nil
	}
	parent, err := ps.GetServiceProcesses(ctx, appName)
	if err != nil {
		return nil, err
	}
	for _, name := range spec.WorkerNames(parent) {
		out[name] = spec.Process{Command: parent[name].Command, Replicas: parent[name].Replicas}
	}
	return out, nil
}

// startPreviewWorkers scales each worker to one once the preview is proven to be on its own database.
// Anything unknown leaves them stopped with a note.
func (rt *Router) startPreviewWorkers(ctx context.Context, preview *store.PreviewEnvironment, appName, previewName string, gs store.GitSource, vars previewEnvVars) []string {
	if !vars.Policy.RunWorkers || vars.PRNumber <= 0 {
		return nil
	}
	if vars.Fork || preview.IsFork {
		return []string{"workers not started: fork previews never run workers"}
	}
	names, err := rt.scalePreviewWorkers(ctx, preview, appName, previewName, gs, vars)
	if err != nil {
		rt.logger.Warn("api: preview workers not started", slog.String("error", err.Error()), slog.String("preview_app", previewName))
		return []string{"workers not started: " + err.Error()}
	}
	if len(names) == 0 {
		return nil
	}
	return []string{"workers started: " + strings.Join(names, ", ") + "; " + previewWorkersSharedQueueWarning}
}

func (rt *Router) scalePreviewWorkers(ctx context.Context, preview *store.PreviewEnvironment, appName, previewName string, gs store.GitSource, vars previewEnvVars) ([]string, error) {
	if !previewWorkersSupported(gs) || !previewHasFreshDatabase(vars.Policy) {
		return nil, errors.New("this preview has no fresh database of its own")
	}
	ps, ok := rt.apps.(processAPIStore)
	if !ok {
		return nil, errors.New("processes are not available")
	}
	stored, err := ps.GetServiceProcesses(ctx, previewName)
	if err != nil {
		return nil, errors.New("the worker definitions could not be read")
	}
	parent, err := ps.GetServiceProcesses(ctx, appName)
	if err != nil {
		return nil, errors.New("the worker definitions could not be read")
	}
	next := maps.Clone(stored)
	var names []string
	for _, name := range spec.WorkerNames(stored) {
		if r := parent[name].Replicas; r != nil && *r == 0 {
			continue
		}
		p, one := next[name], 1
		p.Replicas = &one
		next[name] = p
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, nil
	}
	svc, err := rt.apps.GetDesiredService(ctx, previewName)
	if err != nil {
		return nil, errors.New("the preview app could not be read")
	}
	own, err := rt.previewEnvironments.GetPreviewEphemeralDatabaseByPreviewAndKey(ctx, preview.ID, previewDatabaseSourceKey)
	if err != nil || svc.DatabaseAttachment == nil || svc.DatabaseAttachment.DatabaseName != own.DatabaseName {
		return nil, errors.New("the preview's own database is not attached yet, push again once it is ready")
	}
	if err := rt.checkPreviewDatabaseNeverSeeded(ctx, *own); err != nil {
		return nil, err
	}
	if err := rt.checkPreviewDatabaseIsolation(ctx, appName, previewName, gs, vars); err != nil {
		return nil, err
	}
	delta, err := workerGrowth(svc.Resources, stored, svc.Resources, next)
	if err != nil {
		return nil, fmt.Errorf("the worker reservation could not be computed: %w", err)
	}
	if !delta.Unlimited() {
		project := svc.ProjectID
		if project == "" {
			project = rt.ownerProjectOfApp(ctx, appName)
		}
		release, denial, err := rt.admitQuota(ctx, project, store.ResourceOwner{}, delta)
		if err != nil {
			return nil, errors.New("the quota could not be checked")
		}
		if denial != nil {
			return nil, fmt.Errorf("quota exceeded: %s", denial.message())
		}
		defer release()
	}
	swapped, err := ps.SwapServiceProcesses(ctx, previewName, stored, next)
	if err != nil || !swapped {
		return nil, errors.New("the worker replicas could not be saved")
	}
	// The policy may have been switched off while this deploy ran.
	if !rt.previewSettings(ctx, appName).RunWorkers {
		if _, err := ps.SwapServiceProcesses(ctx, previewName, next, stored); err != nil {
			return nil, fmt.Errorf("workers were switched off but could not be stopped: %w", err)
		}
		return nil, nil
	}
	return names, nil
}

// checkPreviewDatabaseNeverSeeded refuses a database an earlier seed strategy filled: switching to fresh keeps it.
func (rt *Router) checkPreviewDatabaseNeverSeeded(ctx context.Context, own store.PreviewEphemeralDatabase) error {
	unknown := errors.New("it could not be confirmed that the preview database was never seeded")
	restores, ok := rt.previewEnvironments.(interface {
		CloneRestoredInto(ctx context.Context, newDatabaseName string, since time.Time) (bool, error)
	})
	created, err := time.Parse(time.RFC3339Nano, own.CreatedAt)
	if !ok || err != nil {
		return unknown
	}
	seeded, err := restores.CloneRestoredInto(ctx, own.DatabaseName, created)
	if err != nil {
		return unknown
	}
	if seeded || own.Status != store.PreviewEphemeralDatabaseStatusProvisioned {
		return errors.New("the preview database was seeded from a backup, reopen the pull request for a fresh one")
	}
	return nil
}

// stopPreviewWorkers scales every worker of the app's previews to zero.
func (rt *Router) stopPreviewWorkers(ctx context.Context, appName string) error {
	ps, ok := rt.apps.(processAPIStore)
	if !ok {
		return nil
	}
	all, err := rt.previewEnvironments.ListPreviewEnvironments(ctx)
	if err != nil {
		return fmt.Errorf("list previews: %w", err)
	}
	var failed []string
	for _, p := range all {
		if p.AppName != appName || p.PreviewAppID == "" {
			continue
		}
		stored, err := ps.GetServiceProcesses(ctx, p.PreviewAppID)
		if err != nil {
			failed = append(failed, p.PreviewAppID)
			continue
		}
		next, running := maps.Clone(stored), false
		for _, name := range spec.WorkerNames(stored) {
			w, none := next[name], 0
			running = running || w.Replicas == nil || *w.Replicas > 0
			w.Replicas = &none
			next[name] = w
		}
		if !running {
			continue
		}
		if swapped, err := ps.SwapServiceProcesses(ctx, p.PreviewAppID, stored, next); err != nil || !swapped {
			failed = append(failed, p.PreviewAppID)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("workers could not be stopped in %s", strings.Join(failed, ", "))
	}
	return nil
}
