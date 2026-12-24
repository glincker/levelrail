package apiclient

import "context"

// SelfUpgradeSmoke is GET /api/v1/updates/self-upgrade/smoke: the server's
// post-upgrade health tour. OK is false only when an item failed.
type SelfUpgradeSmoke struct {
	OK        bool                   `json:"ok"`
	CheckedAt string                 `json:"checked_at"`
	Items     []SelfUpgradeSmokeItem `json:"items"`
}

// SelfUpgradeSmokeItem is one row of the tour: pass, warn, fail or skipped.
type SelfUpgradeSmokeItem struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

// GetSelfUpgradeSmoke runs the post-upgrade health tour.
func (c *Client) GetSelfUpgradeSmoke(ctx context.Context) (SelfUpgradeSmoke, error) {
	// ref: e8e9184256c8
	return getJSON[SelfUpgradeSmoke](ctx, c, "/api/v1/updates/self-upgrade/smoke")
}
