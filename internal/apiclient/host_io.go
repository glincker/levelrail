package apiclient

import (
	"context"
	"net/url"
)

// HostIOMetric is one disk or interface signal of a server.
type HostIOMetric struct {
	Metric    string    `json:"metric"`
	Latest    float64   `json:"latest"`
	Average   float64   `json:"average"`
	Threshold int       `json:"threshold,omitempty"`
	Warn      bool      `json:"warn"`
	Values    []float64 `json:"values"`
}

// HostIO matches internal/api's hostIOResource.
type HostIO struct {
	Available bool           `json:"available"`
	Metrics   []HostIOMetric `json:"metrics"`
}

// GetNodeHostIO reads a server's disk and network interface health.
func (c *Client) GetNodeHostIO(ctx context.Context, nodeID string) (HostIO, error) {
	// ref: be459b1e1ec0
	return getJSON[HostIO](ctx, c, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/host-io")
}
