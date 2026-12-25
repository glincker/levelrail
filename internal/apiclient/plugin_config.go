package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
)

// PluginConfigField is one setting a plugin declares.
type PluginConfigField struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Required    bool     `json:"required"`
	Secret      bool     `json:"secret"`
}

// PluginSecretMarker stands for a hidden stored value; it or an empty string keeps that value, null removes it.
const PluginSecretMarker = "__unchanged_secret__" //nolint:gosec // G101: a placeholder for a hidden value, not a credential

// PluginConfig is a plugin's settings with secret values replaced by PluginSecretMarker.
type PluginConfig struct {
	Plugin          string                     `json:"plugin"`
	Config          map[string]json.RawMessage `json:"config"`
	SecretSet       []string                   `json:"secret_set"`
	Schema          []PluginConfigField        `json:"schema"`
	SchemaAvailable bool                       `json:"schema_available"`
	NeedsSettings   []string                   `json:"needs_settings"`
	ValuesHidden    bool                       `json:"values_hidden"`
	Revision        string                     `json:"revision"`
}

// PluginConfigResult reports what a save changed.
type PluginConfigResult struct {
	PluginConfig
	Changed      []string `json:"changed"`
	AddedHosts   []string `json:"added_hosts"`
	RemovedHosts []string `json:"removed_hosts"`
	Restarted    bool     `json:"restarted"`
}

// PluginConfigUpdate replaces a plugin's settings.
type PluginConfigUpdate struct {
	Config       map[string]json.RawMessage `json:"config"`
	ConfirmHosts []string                   `json:"confirm_hosts,omitempty"`
	Revision     string                     `json:"revision,omitempty"`
}

// GetPluginConfig calls GET /api/v1/plugin-config/{name}.
func (c *Client) GetPluginConfig(ctx context.Context, name string) (PluginConfig, error) {
	// ref: 045eccedbcbe
	return getJSON[PluginConfig](ctx, c, "/api/v1/plugin-config/"+PathEscape(name))
}

// SetPluginConfig calls PUT /api/v1/plugin-config/{name}.
func (c *Client) SetPluginConfig(ctx context.Context, name string, up PluginConfigUpdate) (PluginConfigResult, error) {
	var out PluginConfigResult
	err := c.do(ctx, http.MethodPut, "/api/v1/plugin-config/"+PathEscape(name), up, &out)
	return out, err
}
