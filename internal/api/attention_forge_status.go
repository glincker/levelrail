package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
)

const (
	envAttentionForgeStatusFailures     = "APP_ATTENTION_FORGE_STATUS_FAILURES"
	defaultAttentionForgeStatusFailures = 3
	forgeStatusScan                     = 20
)

type forgeStatusFailureLister interface {
	forgeStatusLister
	ListForgeStatusFailingApps(ctx context.Context) (map[string]bool, error)
}

// forgeStatusAttentionItems raises one item per app whose newest commit status posts all failed.
func (rt *Router) forgeStatusAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: e801e3667766
	lister, ok := rt.apps.(forgeStatusFailureLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	threshold := min(envInt(envAttentionForgeStatusFailures, defaultAttentionForgeStatusFailures), forgeStatusScan)
	failing, err := lister.ListForgeStatusFailingApps(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list failing forge status failed", slog.String("error", err.Error()))
		return nil
	}
	if len(failing) == 0 {
		return nil
	}
	var items []attention.Item
	for _, app := range rt.attentionAppNames(r) {
		if !failing[app] {
			continue
		}
		reports, err := lister.ListForgeStatusReports(ctx, app, nil, forgeStatusScan)
		if err != nil {
			rt.logger.Warn("api: attention feed: list forge status failed", slog.String("error", err.Error()), slog.String("name", app))
			continue
		}
		failures, lastError := 0, ""
		for _, rep := range reports {
			// A rate limit clears by itself and says nothing about the credentials.
			if strings.HasPrefix(rep.Error, "rate limited") {
				continue
			}
			if rep.Error == "" {
				break
			}
			if failures == 0 {
				lastError = rep.Error
			}
			failures++
		}
		if failures < threshold {
			continue
		}
		// A disconnected source posts nothing more, so its old failures are not actionable.
		if _, err := rt.gitSources.GetGitSource(ctx, app); err != nil {
			continue
		}
		detail := "The last " + strconv.Itoa(failures) + " commit status posts failed. Last error: " + safeNoticeError(lastError)
		it := feedItem(attention.Warning, attention.KindForgeStatusFailing, app, detail, map[string]string{"app": app})
		it.Title = "Commit statuses of " + app + " are not posted"
		it.Action = "Open the app's git source and reconnect it or rotate the token so it may write commit statuses."
		it.Link = "/apps/" + url.PathEscape(app) + "/source"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
