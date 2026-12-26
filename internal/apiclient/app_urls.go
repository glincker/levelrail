package apiclient

import (
	"context"
)

// AppURLAddress is one way to reach an app, from GET /api/v1/apps/{name}/urls.
type AppURLAddress struct {
	Kind          string `json:"kind"`
	Host          string `json:"host,omitempty"`
	URL           string `json:"url,omitempty"`
	Port          int    `json:"port,omitempty"`
	ReachableHint string `json:"reachable_hint"`
	Via           string `json:"via,omitempty"`
}

// AppURLs is the response of GET /api/v1/apps/{name}/urls.
type AppURLs struct {
	App           string          `json:"app"`
	ContainerPort int             `json:"container_port"`
	HostPort      int             `json:"host_port,omitempty"`
	BindAddress   string          `json:"bind_address"`
	Running       bool            `json:"running"`
	Node          string          `json:"node,omitempty"`
	LocalNode     bool            `json:"local_node"`
	Addresses     []AppURLAddress `json:"addresses"`
	NextAction    string          `json:"next_action,omitempty"`
}

// GetAppURLs calls GET /api/v1/apps/{name}/urls.
func (c *Client) GetAppURLs(ctx context.Context, app string) (AppURLs, error) {
	return getJSON[AppURLs](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/urls")
}
