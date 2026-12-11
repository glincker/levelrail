package apiclient

import (
	"context"
	"time"
)

// VolumeStatus is the latest usage reading of one app volume; Status is ok, stale or unmeasured.
type VolumeStatus struct {
	App               string     `json:"app"`
	Volume            string     `json:"volume"`
	NodeID            string     `json:"node_id,omitempty"`
	Status            string     `json:"status"`
	SampledAt         *time.Time `json:"sampled_at,omitempty"`
	UsedBytes         *int64     `json:"used_bytes,omitempty"`
	CapacityBytes     *int64     `json:"capacity_bytes,omitempty"`
	BudgetBytes       int64      `json:"budget_bytes,omitempty"`
	Percent           *float64   `json:"percent,omitempty"`
	GrowthBytesPerDay float64    `json:"growth_bytes_per_day,omitempty"`
	DaysUntilFull     *float64   `json:"days_until_full,omitempty"`
}

// VolumeUsage calls GET /api/v1/storage/volume-usage.
func (c *Client) VolumeUsage(ctx context.Context) ([]VolumeStatus, error) {
	// ref: a7b53fee9e99
	return getJSON[[]VolumeStatus](ctx, c, "/api/v1/storage/volume-usage")
}
