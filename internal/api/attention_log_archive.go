package api

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/attention"
)

// logArchiveAttentionItems names each enabled log archive policy whose last run failed.
// The global policy is shown to instance admins only.
func (rt *Router) logArchiveAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.storage == nil || rt.storage.Archive == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	policies, err := rt.storage.Archive.ListLogArchivePolicies(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list log archive policies failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, p := range policies {
		if !p.Enabled || p.LastError == "" {
			continue
		}
		subject, name, link := p.AppName, "Log archive of "+p.AppName, "/apps/"+url.PathEscape(p.AppName)+"/logs"
		if p.AppName == "" {
			if !rt.isInstanceAdmin(r, abilities) {
				continue
			}
			subject, name, link = "global", "Global log archive", "/settings/storage#log-archive"
		} else if !canSee(p.AppName) {
			continue
		}
		it := feedItem(attention.Warning, attention.KindLogArchiveFailing, subject,
			"The last run failed: "+safeNoticeError(p.LastError), map[string]string{"app": p.AppName, "since": p.LastRunAt})
		it.Title = name + " is failing"
		it.Action = "Check the storage destination. It clears after the next successful run."
		it.Link = link
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
