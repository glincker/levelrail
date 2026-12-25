package apiclient

import (
	"context"
	"net/http"
)

// RunningWorkItem is one restore, copy, backup, import or move that is running.
type RunningWorkItem struct {
	Kind         string `json:"kind"`
	ResourceType string `json:"resource_type"`
	Name         string `json:"name"`
	StartedAt    string `json:"started_at"`
	Resumes      bool   `json:"resumes"`
}

// RunningWork is GET /api/v1/updates/running-work's response.
type RunningWork struct {
	Items  []RunningWorkItem `json:"items"`
	Hidden int               `json:"hidden"`
	Keys   []string          `json:"keys"`
}

// GetRunningWork calls GET /api/v1/updates/running-work.
func (c *Client) GetRunningWork(ctx context.Context) (RunningWork, error) {
	// ref: 342766d36ace
	return getJSON[RunningWork](ctx, c, "/api/v1/updates/running-work")
}

// StartSelfUpgradeAnyway is StartSelfUpgrade over the running work named by cutOff.
func (c *Client) StartSelfUpgradeAnyway(ctx context.Context, target string, ack []string, skipBackup bool, cutOff []string) (SelfUpgradeStarted, error) {
	var out SelfUpgradeStarted
	body := map[string]any{"target": target, "ack": ack, "skip_backup": skipBackup, "upgrade_anyway": true, "cut_off": cutOff}
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/self-upgrade", body, &out)
	return out, err
}
