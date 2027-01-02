package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type webhookInboxPendingLister interface {
	ListWebhookInboxPending(ctx context.Context) ([]store.WebhookInboxPending, error)
}

// webhookInboxAttentionItems names each visible app whose oldest waiting webhook is about to be dropped.
// It reads only counts and times, never headers, bodies or error text.
func (rt *Router) webhookInboxAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: d05a7c3e81b6
	inbox, ok := rt.apps.(webhookInboxPendingLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	warn := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyWebhookInboxExpiryWarn)
	retention := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyWebhookInboxPendingRetention)
	if warn <= 0 || retention <= 0 {
		return nil
	}
	pending, err := inbox.ListWebhookInboxPending(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list waiting webhooks failed", slog.String("error", err.Error()))
		return nil
	}
	if len(pending) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: webhook inbox visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, p := range pending {
		drop := p.Oldest.Add(retention)
		if drop.Sub(now) > warn || !canSee(p.AppName) {
			continue
		}
		svc, err := rt.apps.GetDesiredService(ctx, p.AppName)
		if err != nil {
			continue
		}
		// Rows of an earlier app with the same name cannot be replayed.
		incarnation, err := rt.terminalRecordingIncarnation(ctx, svc)
		if err != nil || incarnation != p.Incarnation {
			continue
		}
		left := roughWait(max(drop.Sub(now), 0))
		it := feedItem(attention.Warning, attention.KindWebhookInboxExpiring, p.AppName,
			"The oldest is dropped in "+left+". Replay the webhooks you need before then.",
			map[string]string{"app": p.AppName, "count": strconv.Itoa(p.Count), "at": drop.UTC().Format(time.RFC3339)})
		it.Title = strconv.Itoa(p.Count) + " webhooks waiting for " + p.AppName
		it.Link = "/apps/" + p.AppName + "/deploy-settings?panel=webhookInbox"
		items = append(items, it)
	}
	return items
}
