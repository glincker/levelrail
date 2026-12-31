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
	var items []attention.Item
	for _, d := range rt.withoutPendingDatabases(ctx, dbs) {
		if d.BackupSchedule == "" || !d.BackupPaused || d.Suspended || !canSee(d.Name) {
			continue
		}
		history, err := rt.backupHistory.ListBackupHistory(ctx, d.Name, attentionBackupLookback, nil)
		if err != nil {
			rt.logger.Warn("api: attention feed: list backups failed", slog.String("name", d.Name), slog.String("error", err.Error()))
			continue
		}
		last := lastGoodBackup(history)
		it, ok := pausedBackupItem(d.Name, d.Name, last, before, map[string]string{"source": "database", "database": d.Name})
		if ok {
			it.Link = "/databases/" + url.PathEscape(d.Name)
			items = append(items, it)
		}
	}
	return items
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
	var items []attention.Item
	for _, c := range cfgs {
		if !canSee(c.ServiceName) {
			continue
		}
		// A deleted app keeps its schedule rows.
		if _, err := rt.apps.GetDesiredService(ctx, c.ServiceName); err != nil {
			continue
		}
		history, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, c.ServiceName, c.VolumeName, attentionBackupLookback, nil)
		if err != nil {
			rt.logger.Warn("api: attention feed: list volume backups failed", slog.String("app", c.ServiceName), slog.String("error", err.Error()))
			continue
		}
		subject := c.ServiceName + "/" + c.VolumeName
		it, ok := pausedBackupItem(subject, subject, lastGoodBackup(history), before,
			map[string]string{"source": "volume", "app": c.ServiceName, "volume": c.VolumeName})
		if ok {
			it.Link = "/apps/" + url.PathEscape(c.ServiceName) + "/volumes"
			items = append(items, it)
		}
	}
	return items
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
	var items []attention.Item
	for _, s := range rows {
		if !canSee(s.App) {
			continue
		}
		if _, err := rt.apps.GetDesiredService(ctx, s.App); err != nil {
			continue
		}
		runs, err := rt.composeDBBackups.ListComposeServiceBackupRuns(ctx, s.App, s.Service, attentionBackupLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list compose backup runs failed", slog.String("app", s.App), slog.String("error", err.Error()))
			continue
		}
		last := ""
		for _, run := range runs {
			if run.Status == store.BackupStatusSucceeded && run.StartedAt > last {
				last = run.StartedAt
			}
		}
		subject := s.App + "/" + s.Service
		it, ok := pausedBackupItem("compose:"+subject, subject, last, before,
			map[string]string{"source": "compose", "app": s.App, "service": s.Service})
		if ok {
			it.Link = "/apps/" + url.PathEscape(s.App) + "/volumes"
			items = append(items, it)
		}
	}
	return items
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
