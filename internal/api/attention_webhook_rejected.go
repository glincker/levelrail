package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type webhookVerdictLister interface {
	ListRecentWebhookVerdicts(ctx context.Context, perService int) (map[string][]store.WebhookDelivery, error)
}

// recentWebhookVerdicts reads every app's newest deliveries at once when the store can, else one per app.
func (rt *Router) recentWebhookVerdicts(ctx context.Context, limit int) func(app string) ([]store.WebhookDelivery, error) {
	if lister, ok := rt.webhookDeliveries.(webhookVerdictLister); ok {
		byApp, err := lister.ListRecentWebhookVerdicts(ctx, limit)
		if err == nil {
			return func(app string) ([]store.WebhookDelivery, error) { return byApp[app], nil }
		}
		rt.logger.Warn("api: attention feed: batch webhook deliveries failed", slog.String("error", err.Error()))
	}
	return func(app string) ([]store.WebhookDelivery, error) {
		return rt.webhookDeliveries.ListWebhookDeliveries(ctx, app, limit, nil)
	}
}

// webhookRejectedAttentionItems names each visible app whose newest pushes were all refused.
// It reads only the signature verdict, never the headers, body or error text.
func (rt *Router) webhookRejectedAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 6fb3c8d4fdcf
	if rt.gitSources == nil || rt.webhookDeliveries == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	after := rt.runtimeSettings.Int(ctx, runtimesettings.KeyWebhookRejectedAttentionAfter)
	if after <= 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: webhook delivery visibility failed", slog.String("error", err.Error()))
		return nil
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list git sources failed", slog.String("error", err.Error()))
		return nil
	}
	recent := rt.recentWebhookVerdicts(ctx, after)
	var items []attention.Item
	for _, s := range sources {
		app := s.ServiceName
		if !canSee(app) {
			continue
		}
		ds, err := recent(app)
		if err != nil {
			rt.logger.Warn("api: attention feed: list webhook deliveries failed", slog.String("name", app), slog.String("error", err.Error()))
			continue
		}
		if len(ds) < after {
			continue
		}
		rejected := true
		for _, d := range ds {
			if d.SignatureValid || !d.Matched {
				rejected = false
				break
			}
		}
		if !rejected {
			continue
		}
		detail := fmt.Sprintf("The newest %d webhook deliveries failed the signature check, so pushes are not deploying.", after)
		it := feedItem(attention.Warning, attention.KindWebhookRejected, app, detail, map[string]string{"app": app})
		it.Title = "Pushes to " + app + " are being rejected"
		it.Action = "Open the source page, then rotate the webhook secret or register the webhook again."
		it.Link = "/apps/" + app + "/source"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
