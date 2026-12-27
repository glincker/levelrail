package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/attention"
)

// notificationChannelAttentionItems lists enabled channels whose newest sends failed. It never carries the target URL.
func (rt *Router) notificationChannelAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: bf39d5db55a1
	if rt.notificationChannels == nil || rt.notificationDeliveries == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	// Instance wide settings, a team-only caller does not see them.
	member, err := rt.callerIsInstanceMember(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: notification channel visibility failed", slog.String("error", err.Error()))
		return nil
	}
	if !member {
		return nil
	}
	channels, err := rt.notificationChannels.ListNotificationChannels(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list notification channels failed", slog.String("error", err.Error()))
		return nil
	}
	streak := rt.channelStreakLookup(r.Context())
	var items []attention.Item
	for _, c := range channels {
		if !c.Enabled {
			continue
		}
		n := streak(c.ID)
		if n == 0 {
			continue
		}
		detail := fmt.Sprintf("The last %d deliveries failed, so alerts sent here are not arriving.", n)
		it := feedItem(attention.Warning, attention.KindNotificationChannelFailing, c.ID, detail,
			map[string]string{"name": c.Name, "count": strconv.Itoa(n)})
		it.Title = "Alert channel " + c.Name + " is failing"
		it.Action = "Open notification channels, check the target and send a test."
		it.Link = "/settings/notification-channels"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
