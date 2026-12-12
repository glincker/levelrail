package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// PrivateAccessLink is one detected Tailscale or WireGuard interface.
type PrivateAccessLink struct {
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Addresses []string `json:"addresses"`
}

// PrivateAccessExposure is one published port or route and who it reaches.
type PrivateAccessExposure struct {
	App    string `json:"app"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
	Bind   string `json:"bind,omitempty"`
	Scope  string `json:"scope"`
}

// PrivateAccessURL is where an app answers on the private address.
type PrivateAccessURL struct {
	App string `json:"app"`
	URL string `json:"url"`
}

// PrivateAccessApp is an app the page can move to the private address.
type PrivateAccessApp struct {
	App      string `json:"app"`
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason,omitempty"`
}

// PrivateAccessRebound is an app an apply moved; Stale means its address is gone.
type PrivateAccessRebound struct {
	App      string `json:"app"`
	Address  string `json:"address"`
	Previous string `json:"previous,omitempty"`
	Stale    bool   `json:"stale"`
	Hint     string `json:"hint,omitempty"`
}

// PrivateAccessRevertResult mirrors POST /api/v1/system/private-access/revert.
type PrivateAccessRevertResult struct {
	Reverted []string           `json:"reverted"`
	Skipped  []PrivateAccessApp `json:"skipped"`
}

// PrivateAccessResource mirrors GET /api/v1/system/private-access.
type PrivateAccessResource struct {
	Detected          bool                    `json:"detected"`
	Links             []PrivateAccessLink     `json:"links"`
	Selected          string                  `json:"selected,omitempty"`
	Address           string                  `json:"address,omitempty"`
	Enabled           bool                    `json:"enabled"`
	DashboardURL      string                  `json:"dashboard_url,omitempty"`
	URLs              []PrivateAccessURL      `json:"urls"`
	Apps              []PrivateAccessApp      `json:"apps"`
	Rebound           []PrivateAccessRebound  `json:"rebound"`
	Exposures         []PrivateAccessExposure `json:"exposures"`
	Public            []PrivateAccessExposure `json:"public"`
	PublicFingerprint string                  `json:"public_fingerprint"`
	Baseline          string                  `json:"baseline,omitempty"`
	Unchanged         *bool                   `json:"unchanged,omitempty"`
}

// GetPrivateAccess calls GET /api/v1/system/private-access; a non-empty
// baseline fingerprint asks whether the public set is still the same.
func (c *Client) GetPrivateAccess(ctx context.Context, baseline string) (PrivateAccessResource, error) {
	// ref: 8f997b13abfd
	path := "/api/v1/system/private-access"
	if baseline != "" {
		path += "?baseline=" + url.QueryEscape(baseline)
	}
	return getJSON[PrivateAccessResource](ctx, c, path)
}

// RevertPrivateAccess calls POST /api/v1/system/private-access/revert.
func (c *Client) RevertPrivateAccess(ctx context.Context, apps []string) (PrivateAccessRevertResult, error) {
	var out PrivateAccessRevertResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/private-access/revert", map[string][]string{"apps": apps}, &out)
	return out, err
}
