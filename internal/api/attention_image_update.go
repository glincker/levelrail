package api

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

// The prefix checkImageUpdateRecorded stores when a check could not run.
const imageUpdateCheckFailedPrefix = "check failed"

// imageUpdateAttentionItems raises one item per enabled app whose last image update check failed.
func (rt *Router) imageUpdateAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: f1587a7a1861
	if rt.imageAutoUpdates == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	rows, err := rt.imageAutoUpdates.ListImageAutoUpdates(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list image auto-updates failed", slog.String("error", err.Error()))
		return nil
	}
	failing := false
	for _, u := range rows {
		failing = failing || (u.Enabled && strings.HasPrefix(u.LastResult, imageUpdateCheckFailedPrefix))
	}
	if !failing {
		return nil
	}
	var items []attention.Item
	for _, name := range rt.attentionAppNames(r) {
		u, ok := rows[name]
		if !ok || !u.Enabled || !strings.HasPrefix(u.LastResult, imageUpdateCheckFailedPrefix) {
			continue
		}
		detail := u.LastResult
		if u.LastCheckedAt != nil {
			detail = "Checked " + u.LastCheckedAt.UTC().Format(time.RFC3339) + ". " + detail
		}
		it := feedItem(attention.Warning, attention.KindScheduleFailing, name, detail, map[string]string{
			"app": name, "source": "image_update",
		})
		it.ID = attention.KindScheduleFailing + ":image_update:" + name
		it.Title = "Image auto update of " + name + " cannot check the registry"
		it.Action = "Check the image reference and the registry login, then run the check again."
		it.Link = "/apps/" + url.PathEscape(name)
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
