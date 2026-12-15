package apiclient

import "context"

// CloudflareOverview is GET /api/v1/cloudflare/overview.
type CloudflareOverview struct {
	Health struct {
		Status string `json:"status"`
		Token  struct {
			Valid     bool    `json:"valid"`
			ExpiresAt *string `json:"expires_at"`
		} `json:"token"`
		LastSyncAt *string `json:"last_sync_at"`
	} `json:"health"`
	Drift struct {
		Total  int `json:"total"`
		ByKind struct {
			DNS    int `json:"dns"`
			Tunnel int `json:"tunnel"`
			Access int `json:"access"`
		} `json:"by_kind"`
	} `json:"drift"`
	Protect struct {
		Posture       string `json:"posture"`
		AppsOpen      int    `json:"apps_open"`
		AppsProtected int    `json:"apps_protected"`
	} `json:"protect"`
	Certs struct {
		Expiring []struct {
			ID        string `json:"id"`
			Hostname  string `json:"hostname"`
			Kind      string `json:"kind"`
			ExpiresAt string `json:"expires_at"`
		} `json:"expiring"`
		WarnDays int `json:"warn_days"`
	} `json:"certs"`
	Activity []struct {
		ID     string `json:"id"`
		At     string `json:"at"`
		By     string `json:"by"`
		Action string `json:"action"`
		Target string `json:"target"`
		Result string `json:"result"`
	} `json:"activity"`
}

// GetCloudflareOverview calls GET /api/v1/cloudflare/overview.
func (c *Client) GetCloudflareOverview(ctx context.Context) (CloudflareOverview, error) {
	// ref: eb28e3d3ddcc
	return getJSON[CloudflareOverview](ctx, c, "/api/v1/cloudflare/overview")
}
