package apiclient

import (
	"context"
	"net/url"
)

// PluginDiagnostics is the last known failure of one plugin.
type PluginDiagnostics struct {
	Name        string   `json:"name"`
	State       string   `json:"state"`
	Running     bool     `json:"running"`
	LastError   string   `json:"last_error"`
	Failures    int      `json:"failures"`
	NextRetryAt string   `json:"next_retry_at,omitempty"`
	CapturedAt  string   `json:"captured_at,omitempty"`
	Output      []string `json:"output"`
	Truncated   bool     `json:"truncated"`

	OutputWithheld bool `json:"output_withheld"`
	ExitCode       *int `json:"exit_code,omitempty"`
}

// PluginKeyUse is one installed plugin signed by a trusted key.
type PluginKeyUse struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	State string `json:"state"`
}

// PluginKeyUses is what stops if a key is no longer trusted.
type PluginKeyUses struct {
	KeyID       string         `json:"key_id"`
	KeyName     string         `json:"key_name"`
	Plugins     []PluginKeyUse `json:"plugins"`
	Fingerprint string         `json:"fingerprint"`
}

// GetPluginDiagnostics calls GET /api/v1/plugin-diagnostics/{name}.
func (c *Client) GetPluginDiagnostics(ctx context.Context, name string) (PluginDiagnostics, error) {
	// ref: dec9ff9ec7b7
	return getJSON[PluginDiagnostics](ctx, c, "/api/v1/plugin-diagnostics/"+PathEscape(name))
}

// GetPluginKeyUses calls GET /api/v1/plugin-keys/{id}/uses.
func (c *Client) GetPluginKeyUses(ctx context.Context, keyID string) (PluginKeyUses, error) {
	return getJSON[PluginKeyUses](ctx, c, "/api/v1/plugin-keys/"+PathEscape(keyID)+"/uses")
}

// RemovePluginKeyConfirmed removes a key only if the plugins it signs are still the listed ones.
func (c *Client) RemovePluginKeyConfirmed(ctx context.Context, keyID, fingerprint string) error {
	return c.del(ctx, "/api/v1/plugin-keys/"+PathEscape(keyID)+"?confirm_uses="+url.QueryEscape(fingerprint))
}
