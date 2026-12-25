package apiclient

import (
	"context"
	"net/http"
)

// CodePasskeysWouldStop is the 409 code sent when saving a dashboard URL would strand registered passkeys.
const CodePasskeysWouldStop = "passkeys_would_stop"

// CodeDashboardURLUnverified is the 409 code sent when the server cannot prove the URL leads to it.
const CodeDashboardURLUnverified = "dashboard_url_unverified"

// DashboardURLUpdate is the PUT /api/v1/settings/dashboard-url body.
type DashboardURLUpdate struct {
	DashboardURL string `json:"dashboard_url"`
	// AcceptPasskeyReset confirms that passkeys bound to the current host stop working.
	AcceptPasskeyReset bool `json:"accept_passkey_reset,omitempty"`
	// AcceptUnverified confirms an address the server cannot prove leads to it.
	AcceptUnverified bool `json:"accept_unverified,omitempty"`
}

// SaveDashboardURL calls PUT /api/v1/settings/dashboard-url with an optional passkey confirmation.
func (c *Client) SaveDashboardURL(ctx context.Context, req DashboardURLUpdate) (DashboardURLResource, error) {
	var out DashboardURLResource
	err := c.do(ctx, http.MethodPut, "/api/v1/settings/dashboard-url", req, &out)
	return out, err
}
