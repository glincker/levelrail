package apiclient

import (
	"context"
	"net/url"
)

// ExportInventory returns the inventory file in "csv" or "md" form.
func (c *Client) ExportInventory(ctx context.Context, format string) ([]byte, error) {
	return c.downloadRaw(ctx, "/api/v1/inventory/export?format="+url.QueryEscape(format))
}
