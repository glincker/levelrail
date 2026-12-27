package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// composeBackupAttentionLookback covers a run in progress on top of the failed one it follows.
const composeBackupAttentionLookback = 5

type scheduledComposeLister interface {
	ListScheduledComposeServices(ctx context.Context) ([]store.ComposeServiceBackup, error)
}

// composeBackupAttentionItems lists scheduled compose database dumps whose newest finished run failed.
// The run error is driver output and stays in the backup history.
func (rt *Router) composeBackupAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 587a1935a9fe
	lister, ok := rt.composeDBBackups.(scheduledComposeLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	scheduled, err := lister.ListScheduledComposeServices(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list compose backup schedules failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range scheduled {
		if !canSee(s.App) {
			continue
		}
		runs, err := rt.composeDBBackups.ListComposeServiceBackupRuns(ctx, s.App, s.Service, composeBackupAttentionLookback)
		if err != nil {
			rt.logger.Warn("api: attention feed: list compose backup runs failed", slog.String("app", s.App), slog.String("error", err.Error()))
			continue
		}
		for _, run := range runs {
			if run.Status == store.BackupStatusRunning {
				continue
			}
			if run.Status == store.BackupStatusFailed {
				items = append(items, composeBackupItem(s.App, s.Service, run.StartedAt))
			}
			break
		}
	}
	return items
}

func composeBackupItem(app, service, since string) attention.Item {
	it := feedItem(attention.Warning, attention.KindServiceBackupFailed, app+"/"+service,
		"The newest database dump failed. Earlier backups are unaffected.",
		map[string]string{"source": "compose", "app": app, "service": service, "since": since})
	it.Title = "Backup of " + app + "/" + service + " failed"
	it.Action = "Open the app volumes, read the backup history and run the backup again."
	it.Link = "/apps/" + app + "/volumes"
	return it
}
