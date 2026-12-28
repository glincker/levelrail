package apiclient

import (
	"context"
	"net/http"
)

// LockdownState mirrors internal/api's lockdownState: what a lock-down replaced.
type LockdownState struct {
	Revision       string   `json:"revision"`
	ReadOnlyRootfs *bool    `json:"read_only_rootfs"`
	Tmpfs          []string `json:"tmpfs"`
	// RuntimeReadOnly is carried so an undo can restore it.
	RuntimeReadOnly *bool `json:"runtime_read_only,omitempty"`
}

// LockdownRequest carries the confirmed suggestion paths, or an undo.
type LockdownRequest struct {
	Tmpfs   []string       `json:"tmpfs"`
	Volumes []string       `json:"volumes"`
	Undo    *LockdownState `json:"undo,omitempty"`
}

// LockdownResult mirrors internal/api's lockdownResult.
type LockdownResult struct {
	App            string         `json:"app"`
	ReadOnlyRootfs *bool          `json:"read_only_rootfs"`
	Tmpfs          []string       `json:"tmpfs"`
	Previous       *LockdownState `json:"previous,omitempty"`
}

// ApplyAppLockdown calls POST /api/v1/apps/{name}/lockdown.
func (c *Client) ApplyAppLockdown(ctx context.Context, name string, req LockdownRequest) (LockdownResult, error) {
	// ref: 0a51e042a3bd
	var out LockdownResult
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/lockdown", req, &out)
	return out, err
}
