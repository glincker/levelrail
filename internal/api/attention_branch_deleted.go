package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

type undeployedNoteStore interface {
	ListUndeployedWebhookNotes(ctx context.Context, perService int) (map[string][]string, error)
}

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
	notes, ok := rt.webhookDeliveries.(undeployedNoteStore)
	if !ok {
		return nil
	}
	byApp, err := notes.ListUndeployedWebhookNotes(ctx, maxWebhookDeliveryLimit)
	if err != nil {
		rt.logger.Warn("api: attention feed: list webhook notes failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range sources {
		app := s.ServiceName
		if !canSee(app) {
			continue
		}
		branch := productionBranch(store.GitSource{Branch: s.Branch})
		want := strings.TrimSpace(productionBranchDeletedMessage(branch))
		// Only notes newer than the last deploy: a later deploy means pushes work again.
		for _, note := range byApp[app] {
			if !strings.HasPrefix(note, want) {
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
