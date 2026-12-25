package apiclient

import (
	"context"
	"net/http"
	"time"
)

// PluginUseRule is an alert rule that delivers through a plugin.
type PluginUseRule struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	App  string `json:"app"`
}

// PluginUseChannel is a notification channel of a plugin's kind and what is routed to it.
type PluginUseChannel struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Enabled     bool            `json:"enabled"`
	Rules       []PluginUseRule `json:"rules"`
	DeployApps  []string        `json:"deploy_apps"`
	Routes      []string        `json:"routes"`
	OnCall      []string        `json:"on_call"`
	DeviceLogin bool            `json:"device_login"`
}

// PluginUseServer is a server a plugin created that is not known to be gone.
type PluginUseServer struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	NodeID      string    `json:"node_id"`
	ConfirmedAt time.Time `json:"confirmed_at"`
}

// PluginUses is what depends on one plugin.
type PluginUses struct {
	Plugin      string             `json:"plugin"`
	Kind        string             `json:"kind"`
	Channels    []PluginUseChannel `json:"channels"`
	InlineRules []PluginUseRule    `json:"inline_rules"`
	DNSProvider bool               `json:"dns_provider"`
	Servers     []PluginUseServer  `json:"servers"`
	Panels      []string           `json:"panels"`
	NotChecked  []string           `json:"not_checked"`
	InUse       bool               `json:"in_use"`
	Fingerprint string             `json:"fingerprint"`
}

// GetPluginUses calls GET /api/v1/plugin-uses/{name}.
func (c *Client) GetPluginUses(ctx context.Context, name string) (PluginUses, error) {
	// ref: 86ab9299b96b
	return getJSON[PluginUses](ctx, c, "/api/v1/plugin-uses/"+PathEscape(name))
}

// DisablePluginIfUnused disables a plugin only when the server finds nothing that uses it.
func (c *Client) DisablePluginIfUnused(ctx context.Context, name string) (Plugin, error) {
	var out Plugin
	err := c.do(ctx, http.MethodPost, "/api/v1/plugins/"+PathEscape(name)+"/disable?if_unused=true", nil, &out)
	return out, err
}

// RemovePluginIfUnused removes a plugin only when the server finds nothing that uses it.
func (c *Client) RemovePluginIfUnused(ctx context.Context, name string) error {
	return c.del(ctx, "/api/v1/plugins/"+PathEscape(name)+"?if_unused=true")
}
