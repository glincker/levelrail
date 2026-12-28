package apiclient

import (
	"context"
	"net/http"
)

// AppFollow is whether this account follows an app's deploys.
type AppFollow struct {
	App       string `json:"app"`
	Following bool   `json:"following"`
	PushReady bool   `json:"push_ready"`
}

// FollowedApps is GET /api/v1/me/follows.
type FollowedApps struct {
	Apps []string `json:"apps"`
}

// SetAppFollow follows or unfollows an app for the token's account.
func (c *Client) SetAppFollow(ctx context.Context, name string, follow bool) (AppFollow, error) {
	// ref: 3d00495f11f4
	method := http.MethodDelete
	if follow {
		method = http.MethodPut
	}
	var out AppFollow
	err := c.do(ctx, method, "/api/v1/apps/"+PathEscape(name)+"/follow", nil, &out)
	return out, err
}

// ListFollowedApps lists the apps the token's account follows.
func (c *Client) ListFollowedApps(ctx context.Context) (FollowedApps, error) {
	return getJSON[FollowedApps](ctx, c, "/api/v1/me/follows")
}
