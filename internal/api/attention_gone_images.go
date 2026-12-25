package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// goneImageCache holds the findings of all apps for one poll, since the feed is read often and
// the stored answers change at most that often.
type goneImageCache struct {
	mu    sync.Mutex
	at    time.Time
	found []goneImage
}

var goneImageCaches sync.Map // *Router -> *goneImageCache

func (rt *Router) cachedGoneImages(ctx context.Context) ([]goneImage, error) {
	// ref: a6a55881d3b9
	v, _ := goneImageCaches.LoadOrStore(rt, &goneImageCache{})
	c := v.(*goneImageCache)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < imageUpstreamPoll {
		return c.found, nil
	}
	found, err := rt.goneImageFindings(ctx)
	if err != nil {
		return nil, err
	}
	c.at, c.found = time.Now(), found
	return found, nil
}

// goneImageAttentionItems raises one item per visible app whose image left its registry. The
// cache holds every app, so visibility is asked for each caller.
func (rt *Router) goneImageAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	found, err := rt.cachedGoneImages(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list gone images failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, g := range found {
		if store.IsCanaryService(g.app) || !canSee(g.app) {
			continue
		}
		severity, action := attention.Warning, "Keep a copy while a server still has the image, or deploy another image"
		if g.kept {
			severity, action = attention.Info, "Deploy the kept copy or another image"
		}
		it := feedItem(severity, attention.KindImageGone, g.app, g.image, map[string]string{
			"app": g.app, "image": g.image, "kept": strconv.FormatBool(g.kept),
		})
		it.Title = "The image of " + g.app + " is gone from its registry"
		it.Action, it.Link = action, "/apps/"+url.PathEscape(g.app)
		if !g.kept {
			it.Link = "/storage"
		}
		items = append(items, it)
	}
	return items
}
