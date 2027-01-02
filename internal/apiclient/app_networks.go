package apiclient

import "context"

// AppNetworkAttachment is one running container on a declared network.
type AppNetworkAttachment struct {
	Container string   `json:"container"`
	IP        string   `json:"ip"`
	Aliases   []string `json:"aliases"`
	Detached  bool     `json:"detached,omitempty"`
}

// AppNetwork mirrors internal/api's appNetworkResource.
type AppNetwork struct {
	Name        string                 `json:"name"`
	DockerName  string                 `json:"docker_name"`
	Subnet      string                 `json:"subnet,omitempty"`
	Gateway     string                 `json:"gateway,omitempty"`
	IPv4Address string                 `json:"ipv4_address,omitempty"`
	Aliases     []string               `json:"aliases"`
	Status      string                 `json:"status"`
	Attachments []AppNetworkAttachment `json:"attachments"`
}

// AppNetworks mirrors internal/api's appNetworksResource.
type AppNetworks struct {
	Networks      []AppNetwork `json:"networks"`
	BlockedReason string       `json:"blocked_reason,omitempty"`
}

// ListAppNetworks calls GET /api/v1/apps/{name}/networks.
func (c *Client) ListAppNetworks(ctx context.Context, name string) (AppNetworks, error) {
	// ref: bd235241a104
	return getJSON[AppNetworks](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/networks")
}
