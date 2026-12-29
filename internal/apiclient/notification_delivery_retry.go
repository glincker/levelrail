package apiclient

import (
	"context"
	"net/http"
)

// RetryNotificationDelivery calls
// POST /api/v1/notification-channels/{id}/deliveries/{delivery}/retry.
func (c *Client) RetryNotificationDelivery(ctx context.Context, channelID, deliveryID string) error {
	// ref: 28d89899366d
	return c.do(ctx, http.MethodPost, "/api/v1/notification-channels/"+PathEscape(channelID)+"/deliveries/"+PathEscape(deliveryID)+"/retry", nil, nil)
}
