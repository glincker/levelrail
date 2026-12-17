package apiclient

import (
	"context"
	"net/http"
)

// SSHGuardBlock is one active block.
type SSHGuardBlock struct {
	IP               string `json:"ip"`
	RemainingSeconds int64  `json:"remaining_seconds"`
}

// SSHGuard is a node's SSH guard state.
type SSHGuard struct {
	NodeID        string          `json:"node_id"`
	Enabled       bool            `json:"enabled"`
	Supported     bool            `json:"supported"`
	Reason        string          `json:"reason,omitempty"`
	Blocks        []SSHGuardBlock `json:"blocks"`
	Allowlist     []string        `json:"allowlist"`
	MaxFailures   int             `json:"max_failures"`
	WindowSeconds int64           `json:"window_seconds"`
	BlockSeconds  int64           `json:"block_seconds"`
	MaxBlocks     int             `json:"max_blocks"`
}

func (c *Client) sshGuard(ctx context.Context, method, id, sub string, body any) (SSHGuard, error) {
	// ref: f7cbe791f65a
	var out SSHGuard
	err := c.do(ctx, method, nodePath(id)+"/ssh-guard"+sub, body, &out)
	return out, err
}

// GetSSHGuard calls GET /api/v1/nodes/{id}/ssh-guard.
func (c *Client) GetSSHGuard(ctx context.Context, id string) (SSHGuard, error) {
	return c.sshGuard(ctx, http.MethodGet, id, "", nil)
}

// SetSSHGuard turns the guard on or off.
func (c *Client) SetSSHGuard(ctx context.Context, id string, enabled bool) (SSHGuard, error) {
	return c.sshGuard(ctx, http.MethodPut, id, "", map[string]bool{"enabled": enabled})
}

// UnblockSSHGuard removes one block.
func (c *Client) UnblockSSHGuard(ctx context.Context, id, ip string) (SSHGuard, error) {
	return c.sshGuard(ctx, http.MethodPost, id, "/unblock", map[string]string{"ip": ip})
}

// UnblockAllSSHGuard removes every block and leaves the guard on.
func (c *Client) UnblockAllSSHGuard(ctx context.Context, id string) (SSHGuard, error) {
	return c.sshGuard(ctx, http.MethodPost, id, "/unblock", map[string]bool{"all": true})
}

// AllowSSHGuard adds or removes an allowlist entry.
func (c *Client) AllowSSHGuard(ctx context.Context, id, cidr string, add bool) (SSHGuard, error) {
	method := http.MethodPost
	if !add {
		method = http.MethodDelete
	}
	return c.sshGuard(ctx, method, id, "/allow", map[string]string{"cidr": cidr})
}
