package apiclient

import (
	"context"
	"encoding/json"
	"net/url"
)

// GetScanExceptionsVEX calls GET /api/v1/apps/{name}/supply-chain/vex. The
// document is returned as sent, so nothing in it is lost when saved.
func (c *Client) GetScanExceptionsVEX(ctx context.Context, name, status, product string) (json.RawMessage, error) {
	// ref: b025423158c2
	q := url.Values{}
	if status != "" {
		q.Set("status", status)
	}
	if product != "" {
		q.Set("product", product)
	}
	path := supplyChainPath(name) + "/vex"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[json.RawMessage](ctx, c, path)
}
