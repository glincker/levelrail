package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// WallboardLink is one read-only board link; Token is set only on creation.
type WallboardLink struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
	Token     string `json:"token,omitempty"`
}

// WallboardLinks matches internal/api's wallboardLinksResource.
type WallboardLinks struct {
	Links []WallboardLink `json:"links"`
}

// ListWallboards reads the board links.
func (c *Client) ListWallboards(ctx context.Context) (WallboardLinks, error) {
	// ref: 4b3d7785211d
	return getJSON[WallboardLinks](ctx, c, "/api/v1/wallboards")
}

// CreateWallboard makes a link valid for days.
func (c *Client) CreateWallboard(ctx context.Context, name string, days int) (WallboardLink, error) {
	var out WallboardLink
	err := c.do(ctx, http.MethodPost, "/api/v1/wallboards", map[string]any{"name": name, "days": days}, &out)
	return out, err
}

// RevokeWallboard deletes a link.
func (c *Client) RevokeWallboard(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/wallboards/"+url.PathEscape(id), nil, nil)
}
