package apiclient

import (
	"context"
	"net/http"
)

// NetworkScanHost is one address that answered a scan.
type NetworkScanHost struct {
	Address string `json:"address"`
	Ports   []int  `json:"ports"`
	Name    string `json:"name,omitempty"`
	Added   bool   `json:"added"`
}

// NetworkScanResult is one scan of this server's own networks.
type NetworkScanResult struct {
	Ranges  []string          `json:"ranges"`
	Hosts   []NetworkScanHost `json:"hosts"`
	Partial bool              `json:"partial"`
}

// ScanNetworkDevices calls POST /api/v1/network-devices/scan.
func (c *Client) ScanNetworkDevices(ctx context.Context, cidr string) (NetworkScanResult, error) {
	// ref: 0c12c187e502
	var out NetworkScanResult
	err := c.do(ctx, http.MethodPost, "/api/v1/network-devices/scan", map[string]string{"cidr": cidr}, &out)
	return out, err
}
