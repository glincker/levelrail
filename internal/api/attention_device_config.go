package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
)

// deviceConfigAttentionItems raises changed or failing router and switch exports for instance admins.
func (rt *Router) deviceConfigAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 27cbf7e02dbc
	if rt.deviceConfigs == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	sources, err := rt.deviceConfigs.Store.ListDeviceConfigSources(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list device config sources failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range sources {
		var title, action string
		switch {
		case s.LastError != "":
			title, action = "Config backup of "+s.Name+" failed", "Open the homelab page and check the address and sign-in."
		case s.ChangeUnread:
			title, action = "Configuration of "+s.Name+" changed", "Review the difference and acknowledge it."
		default:
			continue
		}
		it := feedItem(attention.Warning, attention.KindDeviceConfig, s.Name, title+".", map[string]string{"source": s.ID})
		it.Title, it.Action, it.Link = title, action, "/homelab"
		items = append(items, it)
	}
	return items
}
