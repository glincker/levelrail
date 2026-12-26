package apiclient

import "context"

// RegisterAddress is one address in use and what claims it.
type RegisterAddress struct {
	Address string   `json:"address"`
	Scope   string   `json:"scope"`
	Sources []string `json:"sources"`
	Owners  []string `json:"owners"`
	// Conflict means two different things claim this address.
	Conflict bool `json:"conflict"`
}

// RegisterPort is one published host port.
type RegisterPort struct {
	Server    string `json:"server"`
	ServerID  string `json:"server_id,omitempty"`
	Port      int    `json:"port"`
	Protocol  string `json:"protocol"`
	App       string `json:"app"`
	Container int    `json:"container_port"`
	Conflict  bool   `json:"conflict"`
}

// NetworkRegister is every address and published port.
type NetworkRegister struct {
	Addresses []RegisterAddress `json:"addresses"`
	Ports     []RegisterPort    `json:"ports"`
}

// GetNetworkRegister calls GET /api/v1/network-register.
func (c *Client) GetNetworkRegister(ctx context.Context) (NetworkRegister, error) {
	// ref: 5cfec3ae0fd7
	return getJSON[NetworkRegister](ctx, c, "/api/v1/network-register")
}
