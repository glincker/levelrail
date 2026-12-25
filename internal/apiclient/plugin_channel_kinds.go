package apiclient

import "context"

// PluginChannelKind is one installed notification plugin; the channel kind is "plugin:" plus Name.
type PluginChannelKind struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Running     bool   `json:"running"`
}

// ListPluginChannelKinds calls GET /api/v1/plugin-channel-kinds.
func (c *Client) ListPluginChannelKinds(ctx context.Context) ([]PluginChannelKind, error) {
	// ref: ea2e0c1a7051
	return getJSON[[]PluginChannelKind](ctx, c, "/api/v1/plugin-channel-kinds")
}
