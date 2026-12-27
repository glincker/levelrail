package apiclient

import (
	"context"
	"net/http"
)

// NodeHardware mirrors internal/api's nodeHardwareResponse.
type NodeHardware struct {
	NodeID   string `json:"node_id"`
	Reported bool   `json:"reported"`
	Stale    bool   `json:"stale"`
	Status   string `json:"status"`
	Partial  bool   `json:"partial,omitempty"`
	Message  string `json:"message,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Fix      string `json:"fix,omitempty"`
	DocsPath string `json:"docs_path,omitempty"`
}

// NodeOSUpdates mirrors internal/api's nodeOSUpdatesResource.
type NodeOSUpdates struct {
	Local     bool `json:"local"`
	Enabled   bool `json:"enabled"`
	Supported bool `json:"supported"`
}

// GetNodeHardware calls GET /api/v1/nodes/{id}/hardware.
func (c *Client) GetNodeHardware(ctx context.Context, id string) (NodeHardware, error) {
	// ref: b84adc8b97eb
	return getJSON[NodeHardware](ctx, c, nodePath(id)+"/hardware")
}

// GetNodeOSUpdates calls GET /api/v1/nodes/{id}/os-updates.
func (c *Client) GetNodeOSUpdates(ctx context.Context, id string) (NodeOSUpdates, error) {
	return getJSON[NodeOSUpdates](ctx, c, nodePath(id)+"/os-updates")
}

// SetNodeOSUpdates calls PUT /api/v1/nodes/{id}/os-updates.
func (c *Client) SetNodeOSUpdates(ctx context.Context, id string, enabled bool) (NodeOSUpdates, error) {
	var out NodeOSUpdates
	err := c.do(ctx, http.MethodPut, nodePath(id)+"/os-updates", map[string]bool{"enabled": enabled}, &out)
	return out, err
}
