package apiclient

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

// DiskAutopilotSettings are the live autopilot settings.
type DiskAutopilotSettings struct {
	Enabled              bool    `json:"enabled"`
	ThresholdFreePercent float64 `json:"threshold_free_percent"`
	MaxReclaimBytes      int64   `json:"max_reclaim_bytes"`
	CooldownNS           int64   `json:"cooldown_ns"`
	CacheMaxAgeNS        int64   `json:"cache_max_age_ns"`
	DigestEveryNS        int64   `json:"digest_every_ns"`
}

// DiskAutopilotStatus is the settings, free space and the last real run.
type DiskAutopilotStatus struct {
	Settings      DiskAutopilotSettings `json:"settings"`
	LastRun       *time.Time            `json:"last_run,omitempty"`
	LastReclaimed int64                 `json:"last_reclaimed_bytes"`
	CooldownUntil *time.Time            `json:"cooldown_until,omitempty"`
	FreePercent   float64               `json:"free_percent"`
}

// DiskAutopilotClass is a kind of thing planned or held, with a count and bytes.
type DiskAutopilotClass struct {
	Kind   string `json:"kind"`
	Count  int    `json:"count"`
	Bytes  int64  `json:"bytes"`
	Reason string `json:"reason,omitempty"`
}

// DiskAutopilotResult is one autopilot run or preview.
type DiskAutopilotResult struct {
	Outcome          string               `json:"outcome"`
	Reason           string               `json:"reason,omitempty"`
	DryRun           bool                 `json:"dry_run"`
	FreePercent      float64              `json:"free_percent"`
	ThresholdPercent float64              `json:"threshold_free_percent"`
	CapBytes         int64                `json:"cap_bytes"`
	Planned          []DiskAutopilotClass `json:"planned"`
	Held             []DiskAutopilotClass `json:"held"`
	ReclaimedBytes   int64                `json:"reclaimed_bytes"`
}

// GetDiskAutopilot calls GET /api/v1/system/disk-autopilot.
func (c *Client) GetDiskAutopilot(ctx context.Context) (DiskAutopilotStatus, error) {
	// ref: cf127c0375b9
	return getJSON[DiskAutopilotStatus](ctx, c, "/api/v1/system/disk-autopilot")
}

// SetDiskAutopilot calls PUT /api/v1/system/disk-autopilot.
func (c *Client) SetDiskAutopilot(ctx context.Context, enabled bool) error {
	return c.do(ctx, http.MethodPut, "/api/v1/system/disk-autopilot", map[string]bool{"enabled": enabled}, nil)
}

// RunDiskAutopilot calls POST /api/v1/system/disk-autopilot/run.
func (c *Client) RunDiskAutopilot(ctx context.Context, dryRun bool) (DiskAutopilotResult, error) {
	var out DiskAutopilotResult
	err := c.do(ctx, http.MethodPost, "/api/v1/system/disk-autopilot/run?dry_run="+strconv.FormatBool(dryRun), nil, &out)
	return out, err
}
