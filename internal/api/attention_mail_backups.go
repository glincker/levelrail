package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// mailBackupAttentionItems lists enabled mail backup schedules whose last run failed.
// The run error is driver output and stays in the recovery view.
func (rt *Router) mailBackupAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 1818e36e7f39
	st, ok := rt.mailScheduleStore()
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	scheduled, err := st.ListEnabledMailBackupSchedules(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list mail backup schedules failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range scheduled {
		if s.LastStatus != store.MailBackupRunFailed || !canSee(s.App) {
			continue
		}
		it := feedItem(attention.Warning, attention.KindServiceBackupFailed, s.App,
			"The last scheduled mail backup failed. Earlier backups are unaffected.",
			map[string]string{"source": "mail", "app": s.App, "since": s.LastRunAt})
		it.Title = "Mail backup of " + s.App + " failed"
		it.Action = "Open the mail page, check the backup target and run the backup again."
		it.Link = "/mail"
		items = append(items, it)
	}
	return items
}
