package apiclient

import (
	"context"
	"net/http"
)

// RetryDatabaseProvision calls POST /api/v1/databases/{name}/provision/retry
// with no leftover-volume choice, so it never removes data.
func (c *Client) RetryDatabaseProvision(ctx context.Context, name string) error {
	// ref: 19fc08b2c428
	return c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/provision/retry", nil, nil)
}
