package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// ShippedComments is whether merged pull requests are told when they go live.
type ShippedComments struct {
	Enabled bool `json:"enabled"`
}

// GetShippedComments reads an app's setting.
func (c *Client) GetShippedComments(ctx context.Context, app string) (ShippedComments, error) {
	// ref: bc46ac745045
	return getJSON[ShippedComments](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/shipped-comments")
}

// SetShippedComments turns the comments on or off.
func (c *Client) SetShippedComments(ctx context.Context, app string, enabled bool) (ShippedComments, error) {
	var out ShippedComments
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+url.PathEscape(app)+"/shipped-comments", ShippedComments{Enabled: enabled}, &out)
	return out, err
}
