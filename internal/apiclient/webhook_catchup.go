package apiclient

import (
	"context"
	"net/http"
	"time"
)

// WebhookBacklogItem is one event a status page webhook did not receive.
type WebhookBacklogItem struct {
	ID        string    `json:"id"`
	EventType string    `json:"event_type"`
	Subject   string    `json:"subject,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// WebhookBacklog lists the missed and failed events of a status page webhook, oldest first.
type WebhookBacklog struct {
	Paused bool                 `json:"paused"`
	Capped bool                 `json:"capped"`
	Missed []WebhookBacklogItem `json:"missed"`
	Failed []WebhookBacklogItem `json:"failed"`
}

// WebhookCatchUp counts what a catch-up queued, skipped and left out as unpublished.
type WebhookCatchUp struct {
	Queued      int `json:"queued"`
	Skipped     int `json:"skipped"`
	Unpublished int `json:"unpublished"`
}

// StatusWebhookBacklog calls GET /api/v1/status-page/webhooks/{id}/missed.
func (c *Client) StatusWebhookBacklog(ctx context.Context, id string) (WebhookBacklog, error) {
	// ref: dd5dac22b96b
	return getJSON[WebhookBacklog](ctx, c, statusWebhooksPath+"/"+PathEscape(id)+"/missed")
}

// CatchUpStatusWebhook calls POST /api/v1/status-page/webhooks/{id}/catch-up.
func (c *Client) CatchUpStatusWebhook(ctx context.Context, id, action string, ids []string) (WebhookCatchUp, error) {
	var out WebhookCatchUp
	err := c.do(ctx, http.MethodPost, statusWebhooksPath+"/"+PathEscape(id)+"/catch-up", map[string]any{"action": action, "ids": ids}, &out)
	return out, err
}

// WebhookResend counts the failed deliveries put back in the queue.
type WebhookResend struct {
	Queued int `json:"queued"`
}

// ResendFailedBucketWebhook calls POST /api/v1/storage/buckets/{id}/webhooks/{webhookId}/resend-failed.
func (c *Client) ResendFailedBucketWebhook(ctx context.Context, bucketID, id string) (WebhookResend, error) {
	var out WebhookResend
	err := c.do(ctx, http.MethodPost, bucketWebhooksPath(bucketID)+"/"+PathEscape(id)+"/resend-failed", nil, &out)
	return out, err
}

// EventWebhookIntake counts events discarded since start because the intake buffer was full.
type EventWebhookIntake struct {
	Dropped int64 `json:"dropped"`
}

// GetEventWebhookIntake calls GET /api/v1/event-webhook-intake.
func (c *Client) GetEventWebhookIntake(ctx context.Context) (EventWebhookIntake, error) {
	return getJSON[EventWebhookIntake](ctx, c, "/api/v1/event-webhook-intake")
}
