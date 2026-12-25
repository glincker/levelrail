package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const agentAddressesPath = "/api/v1/mesh/agent-addresses"

// AgentAddressServer is one server and the control plane address it dials.
type AgentAddressServer struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	State      string     `json:"state"`
	Address    string     `json:"address,omitempty"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	Command    string     `json:"command,omitempty"`
}

// AgentOldAddress is an earlier address the agent certificate still covers.
type AgentOldAddress struct {
	Address string     `json:"address"`
	Since   *time.Time `json:"since,omitempty"`
	By      string     `json:"by,omitempty"`
	Added   bool       `json:"added,omitempty"`
	Using   []string   `json:"using"`
	Unclear []string   `json:"unclear"`
	Confirm string     `json:"confirm,omitempty"`
}

// AgentAddresses mirrors GET /api/v1/mesh/agent-addresses.
type AgentAddresses struct {
	Current string               `json:"current"`
	Target  string               `json:"target,omitempty"`
	EnvVar  string               `json:"env_var"`
	Old     []AgentOldAddress    `json:"old"`
	Servers []AgentAddressServer `json:"servers"`
}

// AgentAddresses calls GET /api/v1/mesh/agent-addresses.
func (c *Client) AgentAddresses(ctx context.Context) (AgentAddresses, error) {
	// ref: 21b17ed8a386
	return getJSON[AgentAddresses](ctx, c, agentAddressesPath)
}

// AddAgentAddress calls POST /api/v1/mesh/agent-addresses.
func (c *Client) AddAgentAddress(ctx context.Context, address string) (AgentAddresses, error) {
	var out AgentAddresses
	err := c.do(ctx, http.MethodPost, agentAddressesPath, map[string]string{"address": address}, &out)
	return out, err
}

// ForgetAgentAddress calls DELETE /api/v1/mesh/agent-addresses/{address}. confirm is the value
// listed with the address, needed while servers may still use it.
func (c *Client) ForgetAgentAddress(ctx context.Context, address, confirm string) (AgentAddresses, error) {
	path := agentAddressesPath + "/" + url.PathEscape(address)
	if confirm != "" {
		path += "?confirm=" + url.QueryEscape(confirm)
	}
	var out AgentAddresses
	err := c.do(ctx, http.MethodDelete, path, nil, &out)
	return out, err
}
