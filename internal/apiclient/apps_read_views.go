package apiclient

import (
	"context"
	"encoding/json"
)

// AppReadView fetches one read-only app sub-resource as raw JSON, so the CLI
// can show it without a type per route. view is the path segment after the app name.
func (c *Client) AppReadView(ctx context.Context, name, view string) (json.RawMessage, error) {
	// ref: 6d1fa5ecd20c
	return getJSON[json.RawMessage](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/"+view)
}

// AppAlertHistory calls GET /api/v1/apps/{name}/alert-history.
func (c *Client) AppAlertHistory(ctx context.Context, name string) (json.RawMessage, error) {
	return c.AppReadView(ctx, name, "alert-history")
}

// AppBuckets calls GET /api/v1/apps/{name}/buckets.
func (c *Client) AppBuckets(ctx context.Context, name string) (json.RawMessage, error) {
	return c.AppReadView(ctx, name, "buckets")
}

// AppBadgeSettings calls GET /api/v1/apps/{name}/badge.
func (c *Client) AppBadgeSettings(ctx context.Context, name string) (json.RawMessage, error) {
	return c.AppReadView(ctx, name, "badge")
}
