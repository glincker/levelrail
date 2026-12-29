package apiclient

import (
	"context"
	"net/url"
)

// ListDatabasesFiltered calls GET /api/v1/databases; empty environment or tag does not filter.
func (c *Client) ListDatabasesFiltered(ctx context.Context, environment, tag string) ([]DatabaseResource, error) {
	// ref: 6f7f5e2a6500
	q := url.Values{}
	if environment != "" {
		q.Set("environment", environment)
	}
	if tag != "" {
		q.Set("tag", tag)
	}
	path := "/api/v1/databases"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	return getJSON[[]DatabaseResource](ctx, c, path)
}
