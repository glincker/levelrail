package apiclient

import (
	"context"
	"net/http"
	"time"
)

const imageIntegrityPath = "/api/v1/system/images/integrity"

// ImageIntegrityRow is one tracked image: an app's serving image, or a rollback pin when DeployID is set.
type ImageIntegrityRow struct {
	App            string     `json:"app"`
	NodeID         string     `json:"node_id,omitempty"`
	Image          string     `json:"image"`
	ImageID        string     `json:"image_id,omitempty"`
	DeployID       string     `json:"deploy_id,omitempty"`
	Present        bool       `json:"present"`
	Held           bool       `json:"held"`
	FirstMissingAt *time.Time `json:"first_missing_at,omitempty"`
	CheckedAt      *time.Time `json:"checked_at,omitempty"`
}

// PruneFinding is a scheduled prune command found on the host.
type PruneFinding struct {
	Path    string `json:"path"`
	Command string `json:"command"`
}

// HostPruneScan is the read only scan of the host's cron files and timers.
type HostPruneScan struct {
	Enabled  bool           `json:"enabled"`
	Status   string         `json:"status"`
	Findings []PruneFinding `json:"findings"`
	Unread   []string       `json:"unread,omitempty"`
	Reason   string         `json:"reason,omitempty"`
}

// ImageIntegrity is GET and POST /api/v1/system/images/integrity.
type ImageIntegrity struct {
	HoldersEnabled bool                `json:"holders_enabled"`
	Interval       string              `json:"interval"`
	Missing        int                 `json:"missing"`
	Images         []ImageIntegrityRow `json:"images"`
	HostScan       HostPruneScan       `json:"host_scan"`
	Repaired       int                 `json:"repaired"`
	Unchecked      int                 `json:"unchecked"`
	HoldersCreated int                 `json:"holders_created"`
	HoldersRemoved int                 `json:"holders_removed"`
}

// GetImageIntegrity returns the last integrity result.
func (c *Client) GetImageIntegrity(ctx context.Context) (ImageIntegrity, error) {
	// ref: 1ea72e3f04de
	return getJSON[ImageIntegrity](ctx, c, imageIntegrityPath)
}

// CheckImageIntegrity checks and repairs now.
func (c *Client) CheckImageIntegrity(ctx context.Context) (ImageIntegrity, error) {
	var out ImageIntegrity
	err := c.do(ctx, http.MethodPost, imageIntegrityPath, nil, &out)
	return out, err
}
