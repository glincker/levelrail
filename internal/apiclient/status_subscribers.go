package apiclient

import (
	"context"
	"time"
)

// StatusSubscriber mirrors internal/api's statusSubscriberResource.
type StatusSubscriber struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
}

// StatusSubscribers mirrors internal/api's statusSubscribersResource.
type StatusSubscribers struct {
	Enabled     bool               `json:"enabled"`
	MailReady   bool               `json:"mail_ready"`
	Confirmed   int                `json:"confirmed"`
	Pending     int                `json:"pending"`
	Subscribers []StatusSubscriber `json:"subscribers"`
}

const statusSubscribersPath = "/api/v1/status-page/subscribers"

// ListStatusSubscribers calls GET /api/v1/status-page/subscribers.
func (c *Client) ListStatusSubscribers(ctx context.Context) (StatusSubscribers, error) {
	// ref: 41d173fd5c77
	return getJSON[StatusSubscribers](ctx, c, statusSubscribersPath)
}

// DeleteStatusSubscriber calls DELETE /api/v1/status-page/subscribers/{id}.
func (c *Client) DeleteStatusSubscriber(ctx context.Context, id string) error {
	return c.del(ctx, statusSubscribersPath+"/"+PathEscape(id))
}

// ExportStatusSubscribersCSV calls GET /api/v1/status-page/subscribers/export.
func (c *Client) ExportStatusSubscribersCSV(ctx context.Context) ([]byte, error) {
	return c.downloadRaw(ctx, "/api/v1/status-page/subscribers/export")
}
