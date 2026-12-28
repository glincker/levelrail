package apiclient

import (
	"context"
)

// PreviewQueueEntry is one pull request waiting for a preview slot.
type PreviewQueueEntry struct {
	PRNumber int    `json:"pr_number"`
	Position int    `json:"position"`
	Branch   string `json:"branch"`
	QueuedAt string `json:"queued_at"`
	Reason   string `json:"reason"`
}

// ListPreviewQueue reads appName's waiting pull requests in start order.
func (c *Client) ListPreviewQueue(ctx context.Context, appName string) ([]PreviewQueueEntry, error) {
	// ref: 60435f7b8270
	return getJSON[[]PreviewQueueEntry](ctx, c, "/api/v1/apps/"+PathEscape(appName)+"/previews/queue")
}
