package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/diagbundle"
	"github.com/glincker/levelrail/internal/store"
)

type deadEventWebhookReader interface {
	Dead(ctx context.Context) ([]store.DeadEventWebhook, error)
}

// safeNoticeError strips URLs and credentials from a delivery or provider error before it is shown or sent.
func safeNoticeError(msg string) string {
	// ref: ad46bc3e38f4
	return diagbundle.RedactText(alerting.RedactDeliveryError(msg))
}

// eventWebhookAttentionItems names each event webhook that gave up on deliveries; management is for instance admins only.
func (rt *Router) eventWebhookAttentionItems(r *http.Request, abilities []string) []attention.Item {
	reader, ok := rt.eventWebhooks.(deadEventWebhookReader)
	if !ok || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	dead, err := reader.Dead(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list dead event deliveries failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, d := range dead {
		detail := fmt.Sprintf("%d deliveries were given up on, so the receiver missed those events.", d.Count)
		if d.LastError != "" {
			detail += " Last error: " + safeNoticeError(d.LastError)
		}
		it := feedItem(attention.Warning, attention.KindEventWebhookDead, d.WebhookID, detail,
			map[string]string{"name": d.Name, "count": strconv.Itoa(d.Count)})
		it.Title = "Event webhook " + d.Name + " gave up on deliveries"
		it.Action = "Open event webhooks, fix the receiver and resend the failed deliveries."
		it.Link = "/settings/event-webhooks"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
