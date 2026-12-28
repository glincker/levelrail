package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// HostDisk is one block device of a server.
type HostDisk struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	Model     string `json:"model,omitempty"`
	Serial    string `json:"serial,omitempty"`
	Empty     bool   `json:"empty"`
	Reason    string `json:"reason,omitempty"`
}

// HostDisks matches internal/api's nodeDisksResource.
type HostDisks struct {
	Supported bool       `json:"supported"`
	Reason    string     `json:"reason,omitempty"`
	Disks     []HostDisk `json:"disks"`
}

// DiskPlan is the preview of adding one disk.
type DiskPlan struct {
	Disk        HostDisk `json:"disk"`
	MountPath   string   `json:"mount_path"`
	Fingerprint string   `json:"fingerprint"`
	Commands    []string `json:"commands"`
}

func diskPath(nodeID, disk string) string {
	// ref: 6e6828131863
	return "/api/v1/nodes/" + url.PathEscape(nodeID) + "/disks/" + url.PathEscape(disk)
}

// ListNodeDisks lists a server's disks.
func (c *Client) ListNodeDisks(ctx context.Context, nodeID string) (HostDisks, error) {
	return getJSON[HostDisks](ctx, c, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/disks")
}

// PlanNodeDisk previews adding a disk.
func (c *Client) PlanNodeDisk(ctx context.Context, nodeID, disk string) (DiskPlan, error) {
	return getJSON[DiskPlan](ctx, c, diskPath(nodeID, disk)+"/plan")
}

// FormatNodeDisk formats and mounts an empty disk. confirm is the disk name.
func (c *Client) FormatNodeDisk(ctx context.Context, nodeID, disk, confirm, fingerprint string) (DiskPlan, error) {
	var out DiskPlan
	err := c.do(ctx, http.MethodPost, diskPath(nodeID, disk)+"/format",
		map[string]string{"confirm": confirm, "fingerprint": fingerprint}, &out)
	return out, err
}
