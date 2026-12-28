package apiclient

import (
	"context"
	"net/url"
)

// GPUProcess is the GPU memory one container holds.
type GPUProcess struct {
	Container string  `json:"container"`
	VRAMMiB   float64 `json:"vram_mib"`
}

// NodeGPUMetrics matches internal/api's gpuMetricsResource.
type NodeGPUMetrics struct {
	Available bool           `json:"available"`
	Metrics   []HostIOMetric `json:"metrics"`
	Processes []GPUProcess   `json:"processes"`
}

// GetNodeGPUMetrics reads a server's GPU readings.
func (c *Client) GetNodeGPUMetrics(ctx context.Context, nodeID string) (NodeGPUMetrics, error) {
	// ref: db78993de78f
	return getJSON[NodeGPUMetrics](ctx, c, "/api/v1/nodes/"+url.PathEscape(nodeID)+"/gpu-metrics")
}
