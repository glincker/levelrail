package apiclient

import (
	"context"
	"net/http"
)

// VolumeGrowCheck mirrors internal/api's volumeGrowResource.
type VolumeGrowCheck struct {
	App             string `json:"app"`
	Volume          string `json:"volume"`
	NodeID          string `json:"node_id,omitempty"`
	TargetBytes     int64  `json:"target_bytes"`
	UsedBytes       *int64 `json:"used_bytes,omitempty"`
	NodeFreeBytes   *int64 `json:"node_free_bytes,omitempty"`
	GrowthBytes     int64  `json:"growth_bytes"`
	CanGrow         bool   `json:"can_grow"`
	Applied         bool   `json:"applied"`
	Reason          string `json:"reason,omitempty"`
	Note            string `json:"note"`
	TransferPointer string `json:"transfer_pointer"`
}

// CheckVolumeGrow calls POST /api/v1/apps/{name}/volumes/{volume}/growth-check.
func (c *Client) CheckVolumeGrow(ctx context.Context, name, volume, size string, dryRun bool) (VolumeGrowCheck, error) {
	// ref: b1c7970b7d7e
	var out VolumeGrowCheck
	body := map[string]any{"size": size, "dry_run": dryRun}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/volumes/"+PathEscape(volume)+"/growth-check", body, &out)
	return out, err
}
