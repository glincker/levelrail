package apiclient

import (
	"context"
	"net/http"
)

func oplogCapturePath(name string) string {
	// ref: 1f1e856a8577
	return "/api/v1/databases/" + PathEscape(name) + "/oplog-capture"
}

// EnableOplogCapture calls POST /api/v1/databases/{name}/oplog-capture.
func (c *Client) EnableOplogCapture(ctx context.Context, name, targetID string, retentionDays int) (OplogCaptureResource, error) {
	var out OplogCaptureResource
	err := c.do(ctx, http.MethodPost, oplogCapturePath(name), map[string]any{"target_id": targetID, "retention_days": retentionDays}, &out)
	return out, err
}

// DisableOplogCapture calls DELETE /api/v1/databases/{name}/oplog-capture.
func (c *Client) DisableOplogCapture(ctx context.Context, name string) (OplogCaptureResource, error) {
	var out OplogCaptureResource
	err := c.do(ctx, http.MethodDelete, oplogCapturePath(name), nil, &out)
	return out, err
}

// GetOplogCapture calls GET /api/v1/databases/{name}/oplog-capture.
func (c *Client) GetOplogCapture(ctx context.Context, name string) (OplogCaptureResource, error) {
	return getJSON[OplogCaptureResource](ctx, c, oplogCapturePath(name))
}
