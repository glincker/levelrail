package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// branchDeletedAttentionItems names each visible app whose tracked branch was deleted
// and has not deployed since. It reads only the stored delivery notes.
func (rt *Router) branchDeletedAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 4ee13dbe684b
	if rt.gitSources == nil || rt.webhookDeliveries == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: deleted branch visibility failed", slog.String("error", err.Error()))
		return nil
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list git sources failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range sources {
		app := s.ServiceName
		if !canSee(app) {
			continue
		}
		ds, err := rt.webhookDeliveries.ListWebhookDeliveries(ctx, app, maxWebhookDeliveryLimit, nil)
		if err != nil {
			rt.logger.Warn("api: attention feed: list webhook deliveries failed", slog.String("name", app), slog.String("error", err.Error()))
			continue
		}
		branch := productionBranch(store.GitSource{Branch: s.Branch})
		want := strings.TrimSpace(productionBranchDeletedMessage(branch))
		for _, d := range ds {
			// Newest first: a deploy since the deletion means pushes work again.
			if d.AttemptID != "" {
				break
			}
			if !strings.HasPrefix(d.Note, want) {
				continue
			}
			detail := fmt.Sprintf("The tracked branch %q was deleted, so pushes to other branches do not deploy.", branch)
			it := feedItem(attention.Warning, attention.KindBranchDeleted, app, detail, map[string]string{"app": app})
			it.Title = "The deploy branch of " + app + " was deleted"
			it.Action = "Open the source page and pick the branch to deploy."
			it.Link = "/apps/" + app + "/source"
			it.Class = attention.ClassIncident
			items = append(items, it)
			break
		}
	}
	return items
}
