package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
)

const (
	meUIModePath = "/api/v1/me/preferences/ui-mode"
	meLayoutPath = "/api/v1/me/preferences/layout"
)

// MeUIMode is the account's own usage mode; Mode is nil when it follows the instance.
type MeUIMode struct {
	Mode *string `json:"mode"`
}

// MeLayout is the account's saved layout document; Layout is null when unset.
type MeLayout struct {
	Layout json.RawMessage `json:"layout"`
}

// GetMeUIMode calls GET /api/v1/me/preferences/ui-mode.
func (c *Client) GetMeUIMode(ctx context.Context) (MeUIMode, error) {
	// ref: 4354b34155c4
	return getJSON[MeUIMode](ctx, c, meUIModePath)
}

// SetMeUIMode calls PUT /api/v1/me/preferences/ui-mode.
func (c *Client) SetMeUIMode(ctx context.Context, mode string) (MeUIMode, error) {
	var out MeUIMode
	err := c.do(ctx, http.MethodPut, meUIModePath, map[string]string{"mode": mode}, &out)
	return out, err
}

// ResetMeUIMode calls DELETE /api/v1/me/preferences/ui-mode.
func (c *Client) ResetMeUIMode(ctx context.Context) (MeUIMode, error) {
	var out MeUIMode
	err := c.do(ctx, http.MethodDelete, meUIModePath, nil, &out)
	return out, err
}

// GetMeLayout calls GET /api/v1/me/preferences/layout.
func (c *Client) GetMeLayout(ctx context.Context) (MeLayout, error) {
	return getJSON[MeLayout](ctx, c, meLayoutPath)
}

// SetMeLayout calls PUT /api/v1/me/preferences/layout with the document itself.
func (c *Client) SetMeLayout(ctx context.Context, doc json.RawMessage) (MeLayout, error) {
	var out MeLayout
	err := c.do(ctx, http.MethodPut, meLayoutPath, doc, &out)
	return out, err
}

// ResetMeLayout calls DELETE /api/v1/me/preferences/layout.
func (c *Client) ResetMeLayout(ctx context.Context) (MeLayout, error) {
	var out MeLayout
	err := c.do(ctx, http.MethodDelete, meLayoutPath, nil, &out)
	return out, err
}
