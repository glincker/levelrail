package apiclient

import (
	"context"
	"net/http"
)

// AppShareResource is a network share attached to an app, with its last mount status.
type AppShareResource struct {
	Name          string `json:"name"`
	Share         string `json:"share"`
	ShareID       string `json:"share_id"`
	ContainerPath string `json:"container_path"`
	Subpath       string `json:"subpath,omitempty"`
	ReadOnly      bool   `json:"read_only"`
	Status        string `json:"status"`
	Error         string `json:"error,omitempty"`
	CheckedAt     string `json:"checked_at,omitempty"`
}

// AppShareRequest attaches one share; Share is its name or id.
type AppShareRequest struct {
	Name          string `json:"name"`
	Share         string `json:"share"`
	ContainerPath string `json:"container_path"`
	Subpath       string `json:"subpath,omitempty"`
	ReadOnly      bool   `json:"read_only,omitempty"`
}

// SetAppSharesRequest replaces an app's attached shares.
type SetAppSharesRequest struct {
	Mounts []AppShareRequest `json:"mounts"`
	Force  bool              `json:"force,omitempty"`
}

// AppSharesResponse lists an app's attached shares.
type AppSharesResponse struct {
	Name   string             `json:"name"`
	Mounts []AppShareResource `json:"mounts"`
}

// ListAppShares calls GET /api/v1/apps/{name}/shares.
func (c *Client) ListAppShares(ctx context.Context, name string) (AppSharesResponse, error) {
	// ref: eb8d005c84cd
	return getJSON[AppSharesResponse](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/shares")
}

// SetAppShares calls PUT /api/v1/apps/{name}/shares.
func (c *Client) SetAppShares(ctx context.Context, name string, req SetAppSharesRequest) (AppSharesResponse, error) {
	var out AppSharesResponse
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/shares", req, &out)
	return out, err
}

// CheckAppShares calls POST /api/v1/apps/{name}/shares/check.
func (c *Client) CheckAppShares(ctx context.Context, name string) (AppSharesResponse, error) {
	var out AppSharesResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/shares/check", nil, &out)
	return out, err
}
