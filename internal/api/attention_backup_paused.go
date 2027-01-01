package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type pausedVolumeLister interface {
	ListPausedServiceVolumes(ctx context.Context) ([]store.ServiceVolumeBackupConfig, error)
}

type pausedComposeLister interface {
	ListPausedComposeServices(ctx context.Context) ([]store.ComposeServiceBackup, error)
}

type recentDatabaseBackupLister interface {
	RecentDatabaseBackups(ctx context.Context, names []string, limit int) (map[string][]store.BackupHistory, error)
}

type recentVolumeBackupLister interface {
	RecentServiceVolumeBackups(ctx context.Context, keys []store.ServiceVolumeKey, limit int) (map[store.ServiceVolumeKey][]store.BackupHistory, error)
}

type recentComposeBackupLister interface {
	RecentComposeBackupRuns(ctx context.Context, keys []store.ComposeServiceKey, limit int) (map[store.ComposeServiceKey][]store.ComposeServiceBackupRun, error)
}

// pausedBackupAttentionItems lists paused schedules whose last good backup is old, or that never had one.
func (rt *Router) pausedBackupAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 9161c0674f85
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	days := rt.scheduleSetting(ctx, runtimesettings.KeyPausedBackupDays, 3)
	before := now.Add(-time.Duration(days) * 24 * time.Hour)
	items := rt.pausedDatabaseBackupItems(r, before)
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return items
	}
	items = append(items, rt.pausedVolumeBackupItems(ctx, canSee, before)...)
	return append(items, rt.pausedComposeBackupItems(ctx, canSee, before)...)
}

func (rt *Router) pausedDatabaseBackupItems(r *http.Request, before time.Time) []attention.Item {
	ctx := r.Context()
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list databases failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var names []string
	for _, d := range rt.withoutPendingDatabases(ctx, dbs) {
		if d.BackupSchedule != "" && d.BackupPaused && !d.Suspended && canSee(d.Name) {
			names = append(names, d.Name)
		}
	}
	histories := rt.databaseBackupHistories(ctx, names)
	var items []attention.Item
	for _, name := range names {
		history, ok := histories[name]
		if !ok {
			continue
		}
		it, ok := pausedBackupItem(name, name, lastGoodBackup(history), before, map[string]string{"source": "database", "database": name})
		if ok {
			it.Link = "/databases/" + url.PathEscape(name)
			items = append(items, it)
		}
	}
	return items
}

// databaseBackupHistories has an entry for each name it could read, even an empty one.
func (rt *Router) databaseBackupHistories(ctx context.Context, names []string) map[string][]store.BackupHistory {
	out := make(map[string][]store.BackupHistory, len(names))
	if len(names) == 0 {
		return out
	}
	if batch, ok := rt.backupHistory.(recentDatabaseBackupLister); ok {
		got, err := batch.RecentDatabaseBackups(ctx, names, attentionBackupLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list backups failed", slog.String("error", err.Error()))
			return out
		}
		for _, name := range names {
			out[name] = got[name]
		}
		return out
	}
	for _, name := range names {
		history, err := rt.backupHistory.ListBackupHistory(ctx, name, attentionBackupLookback, nil)
		if err != nil {
			rt.logger.Warn("api: attention feed: list backups failed", slog.String("name", name), slog.String("error", err.Error()))
			continue
		}
		out[name] = history
	}
	return out
}

// existingApps names the apps that still exist, since a deleted app keeps its schedule rows.
func (rt *Router) existingApps(ctx context.Context) map[string]bool {
	members, err := rt.serviceMembership(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	out := make(map[string]bool, len(members))
	for _, m := range members {
		out[m.Name] = true
		// Compose schedules are keyed by the stack, which has no service of its own name.
		if m.AppID != "" {
			out[m.AppID] = true
		}
	}
	return out
}

func (rt *Router) pausedVolumeBackupItems(ctx context.Context, canSee func(string) bool, before time.Time) []attention.Item {
	lister, ok := rt.serviceVolumeBackupSchedule.(pausedVolumeLister)
	if !ok {
		return nil
	}
	cfgs, err := lister.ListPausedServiceVolumes(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list paused volumes failed", slog.String("error", err.Error()))
		return nil
	}
	if len(cfgs) == 0 {
		return nil
	}
	exists := rt.existingApps(ctx)
	var keys []store.ServiceVolumeKey
	for _, c := range cfgs {
		if canSee(c.ServiceName) && exists[c.ServiceName] {
			keys = append(keys, store.ServiceVolumeKey{Service: c.ServiceName, Volume: c.VolumeName})
		}
	}
	histories := rt.volumeBackupHistories(ctx, keys)
	var items []attention.Item
	for _, k := range keys {
		history, ok := histories[k]
		if !ok {
			continue
		}
		subject := k.Service + "/" + k.Volume
		it, ok := pausedBackupItem(subject, subject, lastGoodBackup(history), before,
			map[string]string{"source": "volume", "app": k.Service, "volume": k.Volume})
		if ok {
			it.Link = "/apps/" + url.PathEscape(k.Service) + "/volumes"
			items = append(items, it)
		}
	}
	return items
}

func (rt *Router) volumeBackupHistories(ctx context.Context, keys []store.ServiceVolumeKey) map[store.ServiceVolumeKey][]store.BackupHistory {
	out := make(map[store.ServiceVolumeKey][]store.BackupHistory, len(keys))
	if len(keys) == 0 {
		return out
	}
	if batch, ok := rt.serviceVolumeBackupHistory.(recentVolumeBackupLister); ok {
		got, err := batch.RecentServiceVolumeBackups(ctx, keys, attentionBackupLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list volume backups failed", slog.String("error", err.Error()))
			return out
		}
		for _, k := range keys {
			out[k] = got[k]
		}
		return out
	}
	for _, k := range keys {
		history, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, k.Service, k.Volume, attentionBackupLookback, nil)
		if err != nil {
			rt.logger.Warn("api: attention feed: list volume backups failed", slog.String("app", k.Service), slog.String("error", err.Error()))
			continue
		}
		out[k] = history
	}
	return out
}

func (rt *Router) pausedComposeBackupItems(ctx context.Context, canSee func(string) bool, before time.Time) []attention.Item {
	lister, ok := rt.composeDBBackups.(pausedComposeLister)
	if !ok {
		return nil
	}
	rows, err := lister.ListPausedComposeServices(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list paused compose schedules failed", slog.String("error", err.Error()))
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	exists := rt.existingApps(ctx)
	var keys []store.ComposeServiceKey
	for _, s := range rows {
		if canSee(s.App) && exists[s.App] {
			keys = append(keys, store.ComposeServiceKey{App: s.App, Service: s.Service})
		}
	}
	runsByKey := rt.composeBackupRuns(ctx, keys)
	var items []attention.Item
	for _, k := range keys {
		runs, ok := runsByKey[k]
		if !ok {
			continue
		}
		last := ""
		for _, run := range runs {
			if run.Status == store.BackupStatusSucceeded && run.StartedAt > last {
				last = run.StartedAt
			}
		}
		subject := k.App + "/" + k.Service
		it, ok := pausedBackupItem("compose:"+subject, subject, last, before,
			map[string]string{"source": "compose", "app": k.App, "service": k.Service})
		if ok {
			it.Link = "/apps/" + url.PathEscape(k.App) + "/volumes"
			items = append(items, it)
		}
	}
	return items
}

func (rt *Router) composeBackupRuns(ctx context.Context, keys []store.ComposeServiceKey) map[store.ComposeServiceKey][]store.ComposeServiceBackupRun {
	out := make(map[store.ComposeServiceKey][]store.ComposeServiceBackupRun, len(keys))
	if len(keys) == 0 {
		return out
	}
	if batch, ok := rt.composeDBBackups.(recentComposeBackupLister); ok {
		got, err := batch.RecentComposeBackupRuns(ctx, keys, attentionBackupLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list compose backup runs failed", slog.String("error", err.Error()))
			return out
		}
		for _, k := range keys {
			out[k] = got[k]
		}
		return out
	}
	for _, k := range keys {
		runs, err := rt.composeDBBackups.ListComposeServiceBackupRuns(ctx, k.App, k.Service, attentionBackupLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list compose backup runs failed", slog.String("app", k.App), slog.String("error", err.Error()))
			continue
		}
		out[k] = runs
	}
	return out
}

// lastGoodBackup is the start of the newest succeeded backup, "" when there is none.
func lastGoodBackup(history []store.BackupHistory) string {
	last := ""
	for _, h := range history {
		if h.Status == store.BackupStatusSucceeded && h.StartedAt > last {
			last = h.StartedAt
		}
	}
	return last
}

func pausedBackupItem(key, subject, last string, before time.Time, params map[string]string) (attention.Item, bool) {
	detail := "The schedule is paused and no successful backup is on record."
	if last != "" {
		if at, err := time.Parse(time.RFC3339, last); err == nil && at.After(before) {
			return attention.Item{}, false
		}
		detail = "The schedule is paused and the last successful backup was " + last + "."
		params["since"] = last
	}
	it := feedItem(attention.Warning, attention.KindBackupPaused, subject, detail, params)
	it.ID = attention.KindBackupPaused + ":" + key
	return it, true
}
