package apiclient

import (
	"context"
	"net/http"
)

// NodeDiskGrow is what growing a server's root disk would do.
type NodeDiskGrow struct {
	NodeID          string   `json:"node_id"`
	Device          string   `json:"device,omitempty"`
	Disk            string   `json:"disk,omitempty"`
	Partition       int      `json:"partition,omitempty"`
	Filesystem      string   `json:"filesystem,omitempty"`
	DiskBytes       int64    `json:"disk_bytes"`
	FilesystemBytes int64    `json:"filesystem_bytes"`
	UnusedBytes     int64    `json:"unused_bytes"`
	GrowPartition   bool     `json:"grow_partition"`
	CanGrow         bool     `json:"can_grow"`
	Reason          string   `json:"reason,omitempty"`
	ManualSteps     []string `json:"manual_steps,omitempty"`
	Applied         bool     `json:"applied"`
}

func diskGrowPath(node string) string {
	// ref: ba761254c7d4
	return "/api/v1/nodes/" + PathEscape(node) + "/disk/grow"
}

// GetNodeDiskGrow previews growing the root disk.
func (c *Client) GetNodeDiskGrow(ctx context.Context, node string) (NodeDiskGrow, error) {
	return getJSON[NodeDiskGrow](ctx, c, diskGrowPath(node))
}

// GrowNodeDisk grows the partition and filesystem. The caller supplies the typed word and the owner's proof.
func (c *Client) GrowNodeDisk(ctx context.Context, node, confirm string, proof *StepUpProof) (NodeDiskGrow, error) {
	var out NodeDiskGrow
	err := c.do(ctx, http.MethodPost, diskGrowPath(node), map[string]any{"confirm": confirm, "step_up": proof}, &out)
	return out, err
}
