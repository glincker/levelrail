package apiclient

import (
	"context"
	"net/http"
	"time"
)

const offlineDrivePathAPI = "/api/v1/backups/offline-drive"

// OfflineDriveStatus says whether the backup drive is mounted and what is on it.
type OfflineDriveStatus struct {
	Path      string    `json:"path"`
	Present   bool      `json:"present"`
	Approved  bool      `json:"approved"`
	Problem   string    `json:"problem,omitempty"`
	Source    string    `json:"mount_source,omitempty"`
	LastSeen  time.Time `json:"last_seen,omitzero"`
	Inventory *struct {
		DriveID string `json:"drive_id"`
		Copies  int    `json:"copies"`
		Bytes   int64  `json:"bytes"`
		Newest  string `json:"newest_backup,omitempty"`
	} `json:"inventory,omitempty"`
}

// GetOfflineDrive calls GET /api/v1/backups/offline-drive.
func (c *Client) GetOfflineDrive(ctx context.Context) (OfflineDriveStatus, error) {
	// ref: c9b31917e4c5
	return getJSON[OfflineDriveStatus](ctx, c, offlineDrivePathAPI)
}

// ApproveOfflineDrive approves the drive mounted at the saved folder.
func (c *Client) ApproveOfflineDrive(ctx context.Context) (OfflineDriveStatus, error) {
	var out OfflineDriveStatus
	err := c.do(ctx, http.MethodPost, offlineDrivePathAPI+"/approve", nil, &out)
	return out, err
}

// SyncOfflineDrive asks for a copy pass now.
func (c *Client) SyncOfflineDrive(ctx context.Context) (OfflineDriveStatus, error) {
	var out OfflineDriveStatus
	err := c.do(ctx, http.MethodPost, offlineDrivePathAPI+"/sync", nil, &out)
	return out, err
}
