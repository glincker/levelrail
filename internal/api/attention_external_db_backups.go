package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// externalBackupAttentionLookback reaches past recent failures to the last success the schedule is measured from.
const externalBackupAttentionLookback = 20

type externalBackupScheduleLister interface {
	ListExternalDatabaseBackups(ctx context.Context) ([]store.ExternalDatabaseBackup, error)
}

type recentExternalBackupLister interface {
	RecentExternalBackupRuns(ctx context.Context, names []string, limit int) (map[string][]store.ExternalDatabaseBackupRun, error)
}

// externalBackupAttentionItems lists external databases whose newest finished backup failed or whose schedule was missed.
// The run error is driver output and stays in the backup history.
func (rt *Router) externalBackupAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	lister, ok := rt.externalDBBackups.(externalBackupScheduleLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	schedules, err := lister.ListExternalDatabaseBackups(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list external backup schedules failed", slog.String("error", err.Error()))
		return nil
	}
	grace := envDuration(envAttentionBackupGrace, alerting.DefaultBackupMissingGracePeriod)
	var visible []store.ExternalDatabaseBackup
	var names []string
	for _, s := range schedules {
		if canSee(s.Name) {
			visible, names = append(visible, s), append(names, s.Name)
		}
	}
	runsByName := rt.externalBackupRuns(ctx, names)
	var items []attention.Item
	for _, s := range visible {
		runs, ok := runsByName[s.Name]
		if !ok {
			continue
		}
		if it, ok := externalBackupItem(s, runs, grace, now); ok {
			items = append(items, it)
		}
	}
	return items
}

func (rt *Router) externalBackupRuns(ctx context.Context, names []string) map[string][]store.ExternalDatabaseBackupRun {
	out := make(map[string][]store.ExternalDatabaseBackupRun, len(names))
	if len(names) == 0 {
		return out
	}
	if batch, ok := rt.externalDBBackups.(recentExternalBackupLister); ok {
		got, err := batch.RecentExternalBackupRuns(ctx, names, externalBackupAttentionLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list external backup runs failed", slog.String("error", err.Error()))
			return out
		}
		for _, name := range names {
			out[name] = got[name]
		}
		return out
	}
	for _, name := range names {
		runs, err := rt.externalDBBackups.ListExternalDatabaseBackupRuns(ctx, name, externalBackupAttentionLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list external backup runs failed", slog.String("database", name), slog.String("error", err.Error()))
			continue
		}
		out[name] = runs
	}
	return out
}

func externalBackupItem(s store.ExternalDatabaseBackup, runs []store.ExternalDatabaseBackupRun, grace time.Duration, now time.Time) (attention.Item, bool) {
	history := make([]store.BackupHistory, 0, len(runs))
	var since, detail string
	finished := false
	for _, run := range runs {
		history = append(history, store.BackupHistory{Status: run.Status, StartedAt: run.StartedAt})
		if finished || run.Status == store.BackupStatusRunning {
			continue
		}
		finished = true
		if run.Status == store.BackupStatusFailed {
			since, detail = run.StartedAt, "The newest backup failed. Earlier backups are unaffected."
		}
	}
	if detail == "" && !s.Paused && s.Schedule != "" && len(history) > 0 {
		overdue, anchor, _, err := alerting.BackupOverdue(history, s.Schedule, s.Timezone, grace, now)
		if err == nil && overdue {
			since = anchor.UTC().Format(time.RFC3339)
			detail = "No successful backup since " + since + ", later than its schedule expects."
		}
	}
	if detail == "" {
		return attention.Item{}, false
	}
	it := feedItem(attention.Warning, attention.KindExternalBackupFailing, s.Name, detail,
		map[string]string{"database": s.Name, "since": since})
	it.Title = "Backup of external database " + s.Name + " needs attention"
	it.Action = "Open the database, read the backup history and run the backup again."
	it.Link = "/databases/" + url.PathEscape(s.Name)
	it.Class = attention.ClassIncident
	return it, true
}
