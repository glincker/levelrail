package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kindPublishLockWaiting = "publish_lock_waiting"
	// Hours a held build waits before Status mentions it; 0 or unset shows it at once.
	keyPublishLockNoticeHours = "deploy.publish_lock_notice_hours"
)

type publishLockLister interface {
	ListPublishLocks(ctx context.Context) ([]store.WaitingPublishLock, error)
}

// publishLockAttentionItems names each visible locked app whose finished builds are not going live.
func (rt *Router) publishLockAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 181ad0807ed6
	lister, ok := rt.publishLocks.(publishLockLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	locks, err := lister.ListPublishLocks(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list publish locks failed", slog.String("error", err.Error()))
		return nil
	}
	if len(locks) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: publish lock visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var wait time.Duration
	if rt.runtimeSettings != nil {
		wait = time.Duration(rt.runtimeSettings.Int(ctx, keyPublishLockNoticeHours)) * time.Hour
	}
	var items []attention.Item
	for _, l := range locks {
		if l.Waiting == 0 || l.WaitingSince == nil || now.Sub(*l.WaitingSince) < wait || !canSee(l.ServiceName) {
			continue
		}
		app := l.ServiceName
		count := strconv.Itoa(l.Waiting)
		it := feedItem(attention.Warning, kindPublishLockWaiting, app,
			"Publishing is locked and "+count+" finished build(s) are waiting.",
			map[string]string{"app": app, "count": count, "by": l.LockedBy})
		it.Title = "Builds of " + app + " are not going live"
		it.Action = "Open the app, then publish the newest build or unlock publishing."
		it.Link = "/apps/" + url.PathEscape(app)
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
