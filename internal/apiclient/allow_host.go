package apiclient

import (
	"context"
	"net/http"
)

// AllowHost is the refused host and how it can be allowed.
type AllowHost struct {
	Host      string `json:"host,omitempty"`
	Framework string `json:"framework,omitempty"`
	Action    string `json:"action"`
	Variable  string `json:"variable,omitempty"`
	Value     string `json:"value,omitempty"`
	DeployID  string `json:"deploy_id,omitempty"`
	Applied   bool   `json:"applied,omitempty"`
}

func allowHostPath(app string) string {
	// ref: 07b6c18a67a4
	return "/api/v1/apps/" + PathEscape(app) + "/allow-host"
}

// GetAllowHost calls GET /api/v1/apps/{name}/allow-host.
func (c *Client) GetAllowHost(ctx context.Context, app string) (AllowHost, error) {
	return getJSON[AllowHost](ctx, c, allowHostPath(app))
}

// ApplyAllowHost calls POST /api/v1/apps/{name}/allow-host.
func (c *Client) ApplyAllowHost(ctx context.Context, app string) (AllowHost, error) {
	var out AllowHost
	err := c.do(ctx, http.MethodPost, allowHostPath(app), nil, &out)
	return out, err
}
