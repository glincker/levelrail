package alerting

import (
	"context"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// PreviewScope names what belongs to pull request previews, which default rules and the digest leave out.
type PreviewScope struct {
	Services  map[string]bool
	Databases map[string]bool
}

// PreviewScopeSource reads the current scope; an empty scope leaves nothing out.
type PreviewScopeSource func(ctx context.Context) (PreviewScope, error)

// SetPreviewScope keeps previews out of the seeded platform rules; rules an operator made are unaffected.
func (e *Engine) SetPreviewScope(src PreviewScopeSource) { e.previewScope = src }

// loadPreviewScope never silences on a failed lookup: it logs and returns an empty scope.
func loadPreviewScope(ctx context.Context, src PreviewScopeSource, logger *slog.Logger) PreviewScope {
	// ref: 3429e4ceb8f6
	if src == nil {
		return PreviewScope{}
	}
	scope, err := src(ctx)
	if err != nil {
		if logger != nil {
			logger.Warn("alerting: preview lookup failed, previews are alerted on", slog.String("error", err.Error()))
		}
		return PreviewScope{}
	}
	return scope
}

// previewScopedKind limits the lookup to the kinds that read an app or database.
func previewScopedKind(r Rule) bool {
	switch r.Kind {
	case KindCrashloop, KindAppUnhealthy, KindDeployFailed, KindDatabaseDown, KindDatabaseBackupStale, KindBackupFailed:
		return true
	}
	return r.ID == DefaultErrorRateRuleID || IsDatabaseHealthKind(r.Kind)
}

// without copies the restart counts minus the skipped services.
func (t *RestartTracker) without(skip map[string]bool) *RestartTracker {
	if t == nil || len(skip) == 0 {
		return t
	}
	skipped := func(resourceID string) bool { return skip[strings.TrimPrefix(resourceID, "service:")] }
	t.mu.Lock()
	defer t.mu.Unlock()
	out := &RestartTracker{restarts: maps.Clone(t.restarts), workers: maps.Clone(t.workers), watchFrom: t.watchFrom}
	maps.DeleteFunc(out.restarts, func(id string, _ []time.Time) bool { return skipped(id) })
	maps.DeleteFunc(out.workers, func(k workerKey, _ []time.Time) bool { return skipped(k.resourceID) })
	// The copied slices are detached so a later prune of the live tracker cannot rewrite them.
	for id, stamps := range out.restarts {
		out.restarts[id] = append([]time.Time(nil), stamps...)
	}
	for key, stamps := range out.workers {
		out.workers[key] = append([]time.Time(nil), stamps...)
	}
	return out
}

type previewFreeHealth struct {
	AppHealthSource
	skip map[string]bool
}

func (s previewFreeHealth) UnhealthyApps() []UnhealthyApp {
	var out []UnhealthyApp
	for _, a := range s.AppHealthSource.UnhealthyApps() {
		if !s.skip[a.Service] {
			out = append(out, a)
		}
	}
	return out
}

type previewFreeDeploys struct {
	DeployFailureSource
	skip map[string]bool
}

func (s previewFreeDeploys) RecentDeployFailures(since time.Time) []DeployFailure {
	var out []DeployFailure
	for _, f := range s.DeployFailureSource.RecentDeployFailures(since) {
		if !s.skip[f.AppName] {
			out = append(out, f)
		}
	}
	return out
}

type previewFreeDatabaseAlerts struct {
	DatabaseAlertSource
	skip map[string]bool
}

func (s previewFreeDatabaseAlerts) DatabaseAlertInputs(ctx context.Context) ([]DatabaseAlertInput, error) {
	all, err := s.DatabaseAlertSource.DatabaseAlertInputs(ctx)
	if err != nil {
		return nil, err
	}
	var out []DatabaseAlertInput
	for _, d := range all {
		if !s.skip[d.Name] {
			out = append(out, d)
		}
	}
	return out, nil
}

// previewFreeBackups also lists databases, which is what the fan-out rules iterate.
type previewFreeBackups struct {
	DatabaseBackupSource
	lister DatabaseLister
	skip   map[string]bool
}

func (s previewFreeBackups) ListDesiredDatabases(ctx context.Context) ([]store.DesiredDatabase, error) {
	all, err := s.lister.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, err
	}
	return withoutDatabases(all, s.skip), nil
}

func backupsWithout(src BackupSource, skip map[string]bool) DatabaseBackupSource {
	lister, ok := src.(DatabaseLister)
	if !ok || len(skip) == 0 {
		return src
	}
	return previewFreeBackups{DatabaseBackupSource: src, lister: lister, skip: skip}
}

func withoutDatabases(all []store.DesiredDatabase, skip map[string]bool) []store.DesiredDatabase {
	var out []store.DesiredDatabase
	for _, d := range all {
		if !skip[d.Name] {
			out = append(out, d)
		}
	}
	return out
}

func withoutServices(all []store.DesiredService, skip map[string]bool) []store.DesiredService {
	var out []store.DesiredService
	for _, s := range all {
		if !skip[s.Name] {
			out = append(out, s)
		}
	}
	return out
}
