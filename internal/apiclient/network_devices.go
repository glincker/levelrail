package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

const networkDevicesPath = "/api/v1/network-devices"

// NetworkDeviceRequest is what an operator sets on a network device.
type NetworkDeviceRequest struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	Kind     string `json:"kind"`
	AdminURL string `json:"admin_url,omitempty"`
}

// NetworkDevice is a device with its last reachability check.
type NetworkDevice struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Address       string `json:"address"`
	Kind          string `json:"kind"`
	AdminURL      string `json:"admin_url,omitempty"`
	Status        string `json:"status"`
	LastCheckedAt string `json:"last_checked_at,omitempty"`
	LastOnlineAt  string `json:"last_online_at,omitempty"`
	// Reported by the device and unverified: display only.
	CertExpiresAt   string `json:"cert_expires_at,omitempty"`
	CertSubject     string `json:"cert_subject,omitempty"`
	CertIssuer      string `json:"cert_issuer,omitempty"`
	CertFingerprint string `json:"cert_fingerprint,omitempty"`
	// expired or expiring_soon, omitted otherwise.
	CertStatus string `json:"cert_status,omitempty"`
}

// ListNetworkDevices calls GET /api/v1/network-devices.
func (c *Client) ListNetworkDevices(ctx context.Context) ([]NetworkDevice, error) {
	out, err := getJSON[struct {
		Devices []NetworkDevice `json:"devices"`
	}](ctx, c, "/api/v1/network-devices")
	return out.Devices, err
}

// CreateNetworkDevice calls POST /api/v1/network-devices.
func (c *Client) CreateNetworkDevice(ctx context.Context, req NetworkDeviceRequest) (NetworkDevice, error) {
	var out NetworkDevice
	err := c.do(ctx, http.MethodPost, networkDevicesPath, req, &out)
	return out, err
}

// UpdateNetworkDevice calls PUT /api/v1/network-devices/{id}.
func (c *Client) UpdateNetworkDevice(ctx context.Context, id string, req NetworkDeviceRequest) (NetworkDevice, error) {
	var out NetworkDevice
	err := c.do(ctx, http.MethodPut, networkDevicesPath+"/"+url.PathEscape(id), req, &out)
	return out, err
}

// DeleteNetworkDevice calls DELETE /api/v1/network-devices/{id}.
func (c *Client) DeleteNetworkDevice(ctx context.Context, id string) error {
	return c.del(ctx, networkDevicesPath+"/"+url.PathEscape(id))
}
