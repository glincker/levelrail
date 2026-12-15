package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// WebhookAttemptResource is one logged outbound webhook attempt. It holds a digest and size, never the payload.
type WebhookAttemptResource struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	TargetID      string `json:"target_id"`
	DeliveryID    string `json:"delivery_id"`
	Event         string `json:"event"`
	Attempt       int    `json:"attempt"`
	StatusCode    int    `json:"status_code"`
	DurationMS    int64  `json:"duration_ms"`
	Error         string `json:"error,omitempty"`
	PayloadSHA256 string `json:"payload_sha256"`
	PayloadBytes  int    `json:"payload_bytes"`
	CreatedAt     string `json:"created_at"`
}

// WebhookRedeliverResource acknowledges a queued redelivery.
type WebhookRedeliverResource struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	TargetID   string `json:"target_id"`
	DeliveryID string `json:"delivery_id"`
	State      string `json:"state"`
}

// ListWebhookAttempts calls GET /api/v1/webhook-deliveries?target=&limit=.
func (c *Client) ListWebhookAttempts(ctx context.Context, target string, limit int) ([]WebhookAttemptResource, error) {
	// ref: 161d63146ed7
	q := url.Values{"target": {target}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	return getJSON[[]WebhookAttemptResource](ctx, c, "/api/v1/webhook-deliveries?"+q.Encode())
}

// GetWebhookAttempt calls GET /api/v1/webhook-deliveries/{id}.
func (c *Client) GetWebhookAttempt(ctx context.Context, id string) (WebhookAttemptResource, error) {
	return getJSON[WebhookAttemptResource](ctx, c, "/api/v1/webhook-deliveries/"+PathEscape(id))
}

// RedeliverWebhook calls POST /api/v1/webhook-deliveries/{id}/redeliver.
func (c *Client) RedeliverWebhook(ctx context.Context, id string) (WebhookRedeliverResource, error) {
	var out WebhookRedeliverResource
	err := c.do(ctx, http.MethodPost, "/api/v1/webhook-deliveries/"+PathEscape(id)+"/redeliver", nil, &out)
	return out, err
}
