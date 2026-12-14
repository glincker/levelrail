package apiclient

import (
	"context"
	"net/http"
	"time"
)

// BucketWebhook mirrors internal/api's bucketWebhookResource. SigningSecret is set only by create.
type BucketWebhook struct {
	ID            string    `json:"id,omitempty"`
	URL           string    `json:"url"`
	Events        []string  `json:"events"`
	Prefix        string    `json:"prefix"`
	CreatedAt     time.Time `json:"created_at,omitempty"`
	SigningSecret string    `json:"signing_secret,omitempty"`
}

// BucketWebhookDelivery mirrors internal/api's bucketWebhookDeliveryResource.
type BucketWebhookDelivery struct {
	ID          string     `json:"id"`
	EventID     string     `json:"event_id"`
	EventType   string     `json:"event_type"`
	State       string     `json:"state"`
	Attempts    int        `json:"attempts"`
	StatusCode  int        `json:"status_code"`
	LastError   string     `json:"last_error,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	DeliveredAt *time.Time `json:"delivered_at,omitempty"`
}

func bucketWebhooksPath(bucketID string) string {
	// ref: 97f36deba274
	return "/api/v1/storage/buckets/" + PathEscape(bucketID) + "/webhooks"
}

// ListBucketWebhooks calls GET /api/v1/storage/buckets/{id}/webhooks.
func (c *Client) ListBucketWebhooks(ctx context.Context, bucketID string) ([]BucketWebhook, error) {
	return getJSON[[]BucketWebhook](ctx, c, bucketWebhooksPath(bucketID))
}

// CreateBucketWebhook calls POST /api/v1/storage/buckets/{id}/webhooks.
func (c *Client) CreateBucketWebhook(ctx context.Context, bucketID string, w BucketWebhook) (BucketWebhook, error) {
	var out BucketWebhook
	err := c.do(ctx, http.MethodPost, bucketWebhooksPath(bucketID), w, &out)
	return out, err
}

// DeleteBucketWebhook calls DELETE /api/v1/storage/buckets/{id}/webhooks/{webhookId}.
func (c *Client) DeleteBucketWebhook(ctx context.Context, bucketID, id string) error {
	return c.del(ctx, bucketWebhooksPath(bucketID)+"/"+PathEscape(id))
}

// ListBucketWebhookDeliveries calls GET /api/v1/storage/buckets/{id}/webhooks/{webhookId}/deliveries.
func (c *Client) ListBucketWebhookDeliveries(ctx context.Context, bucketID, id string) ([]BucketWebhookDelivery, error) {
	return getJSON[[]BucketWebhookDelivery](ctx, c, bucketWebhooksPath(bucketID)+"/"+PathEscape(id)+"/deliveries")
}
