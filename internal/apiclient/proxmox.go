package apiclient

import (
	"context"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/proxmox"
)

// ProxmoxStatus is the stored connection without its secret.
type ProxmoxStatus struct {
	Connected   bool   `json:"connected"`
	URL         string `json:"url,omitempty"`
	TokenID     string `json:"token_id,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

const proxmoxPath = "/api/v1/proxmox"

// GetProxmox reads the connection.
func (c *Client) GetProxmox(ctx context.Context) (ProxmoxStatus, error) {
	// ref: 5b9ecc16184a
	return getJSON[ProxmoxStatus](ctx, c, proxmoxPath)
}

// ConnectProxmox tests and stores a connection.
func (c *Client) ConnectProxmox(ctx context.Context, cfg proxmox.Config) (ProxmoxStatus, error) {
	var out ProxmoxStatus
	err := c.do(ctx, http.MethodPut, proxmoxPath, cfg, &out)
	return out, err
}

// DisconnectProxmox forgets the connection.
func (c *Client) DisconnectProxmox(ctx context.Context) error {
	return c.do(ctx, http.MethodDelete, proxmoxPath, nil, nil)
}

// ProxmoxInventory lists the cluster.
func (c *Client) ProxmoxInventory(ctx context.Context) (proxmox.Inventory, error) {
	return getJSON[proxmox.Inventory](ctx, c, proxmoxPath+"/inventory")
}

// ProxmoxBackups reports the backup state of every guest.
func (c *Client) ProxmoxBackups(ctx context.Context) (proxmox.Backups, error) {
	return getJSON[proxmox.Backups](ctx, c, proxmoxPath+"/backups")
}

// ProxmoxBackupNow starts a backup of one guest and returns the Proxmox task id.
func (c *Client) ProxmoxBackupNow(ctx context.Context, vmid int, storage string) (string, error) {
	var out struct {
		Task string `json:"task"`
	}
	body := map[string]any{"vmid": vmid, "storage": storage, "confirm": strconv.Itoa(vmid)}
	err := c.do(ctx, http.MethodPost, proxmoxPath+"/backups", body, &out)
	return out.Task, err
}
