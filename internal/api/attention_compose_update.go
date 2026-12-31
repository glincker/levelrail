package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

type failedComposeUpdateLister interface {
	ListFailedComposeUpdatePolicies(ctx context.Context) ([]store.ComposeUpdatePolicy, error)
}

// composeUpdateAttentionItems lists stacks whose last unattended image update failed.
func (rt *Router) composeUpdateAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 3c90af6d5b8c
	lister, ok := rt.apps.(failedComposeUpdateLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	failed, err := lister.ListFailedComposeUpdatePolicies(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list failed compose updates failed", slog.String("error", err.Error()))
		return nil
	}
	if len(failed) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, p := range failed {
		if !canSee(p.AppID) {
			continue
		}
		it := feedItem("warning", attention.KindScheduleFailing, p.AppID, safeNoticeError(p.LastResult),
			map[string]string{"app": p.AppID, "source": "compose_update"})
		it.ID = attention.KindScheduleFailing + ":compose_update:" + p.AppID
		it.Title = "Auto update of " + p.AppID + " failed"
		items = append(items, it)
	}
	return items
}
