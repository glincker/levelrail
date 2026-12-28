package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// StoragePool is one ZFS pool or Btrfs filesystem.
type StoragePool struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Errors    int64  `json:"errors"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	UsedBytes int64  `json:"used_bytes,omitempty"`
	Scrub     string `json:"scrub,omitempty"`
}

// StoragePools matches internal/api's storagePoolsResource.
type StoragePools struct {
	Supported bool          `json:"supported"`
	Pools     []StoragePool `json:"pools"`
}

// ListStoragePools reads a server's ZFS and Btrfs pools.
func (c *Client) ListStoragePools(ctx context.Context, nodeID string) (StoragePools, error) {
	// ref: 48d7dba8cd3b
	return getJSON[StoragePools](ctx, c, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/storage-pools")
}

// ScrubStoragePool starts a scrub.
func (c *Client) ScrubStoragePool(ctx context.Context, nodeID, kind, name string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/storage-pools/scrub",
		map[string]string{"kind": kind, "name": name}, nil)
}
