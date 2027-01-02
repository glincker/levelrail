package api

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/attention"
)

// statusWebhookAutoPauseReason is the paused_reason the store writes when it pauses a subscriber itself.
const statusWebhookAutoPauseReason = "too many consecutive failures"

// Deliveries scanned, newest first, for the error that led to the pause.
const statusWebhookErrorScan = 20

type statusWebhookErrorLister interface {
	LatestStatusWebhookErrors(ctx context.Context, webhookIDs []string, scanDepth int) (map[string]string, error)
}

func (rt *Router) statusWebhookErrors(ctx context.Context, ids []string) map[string]string {
	out := map[string]string{}
	if len(ids) == 0 {
		return out
	}
	if batch, ok := rt.statusHooksStore.(statusWebhookErrorLister); ok {
		got, err := batch.LatestStatusWebhookErrors(ctx, ids, statusWebhookErrorScan)
		if err != nil {
			rt.logger.Warn("api: attention feed: list status webhook deliveries failed", slog.String("error", err.Error()))
			return out
		}
		return got
	}
	for _, id := range ids {
		deliveries, err := rt.statusHooksStore.ListStatusWebhookDeliveries(ctx, id, statusWebhookErrorScan)
		if err != nil {
			rt.logger.Warn("api: attention feed: list status webhook deliveries failed", slog.String("error", err.Error()))
		}
		for _, d := range deliveries {
			if d.LastError != "" {
				out[id] = d.LastError
				break
			}
		}
	}
	return out
}

// statusWebhookAttentionItems names each auto-paused status webhook; management is for instance admins only.
func (rt *Router) statusWebhookAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 0f192cea8b77
	if rt.statusHooksStore == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	ctx := r.Context()
	hooks, err := rt.statusHooksStore.ListStatusWebhooks(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list status webhooks failed", slog.String("error", err.Error()))
		return nil
	}
	var ids []string
	for _, h := range hooks {
		if h.Paused && h.PausedReason == statusWebhookAutoPauseReason {
			ids = append(ids, h.ID)
		}
	}
	lastErrors := rt.statusWebhookErrors(ctx, ids)
	var items []attention.Item
	for _, h := range hooks {
		if !h.Paused || h.PausedReason != statusWebhookAutoPauseReason {
			continue
		}
		// The URL can carry a token, so it is never the name.
		name := h.Label
		if name == "" {
			name = h.ID
		}
		detail := "Paused after " + strconv.Itoa(h.ConsecutiveFailures) + " failed deliveries, so subscribers are missing events."
		if msg := lastErrors[h.ID]; msg != "" {
			detail += " Last error: " + safeNoticeError(msg)
		}
		it := feedItem(attention.Warning, attention.KindStatusWebhookPaused, h.ID, detail, map[string]string{"id": h.ID, "name": name})
		it.Title = "Status webhook " + name + " was paused"
		it.Action = "Fix the receiver, then resume the webhook on the status page settings."
		it.Link = "/settings/status-page"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
