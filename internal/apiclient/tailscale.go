package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// TailscaleNode is one Tailscale device as its own daemon reports it.
type TailscaleNode struct {
	Tailnet       string     `json:"tailnet"`
	Name          string     `json:"name"`
	URL           string     `json:"url,omitempty"`
	Addresses     []string   `json:"addresses"`
	MagicDNS      bool       `json:"magic_dns"`
	HTTPS         bool       `json:"https"`
	FunnelAllowed bool       `json:"funnel_allowed"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	ExpiresSoon   bool       `json:"expires_soon"`
	Version       string     `json:"version,omitempty"`
}

// TailscaleServe is one target published on the tailnet.
type TailscaleServe struct {
	Target   string   `json:"target"`
	App      string   `json:"app,omitempty"`
	Port     int      `json:"port"`
	URL      string   `json:"url,omitempty"`
	Public   bool     `json:"public"`
	Warnings []string `json:"warnings,omitempty"`
}

// TailscaleGuide is a command to run on the host yourself.
type TailscaleGuide struct {
	Target  string `json:"target"`
	App     string `json:"app,omitempty"`
	URL     string `json:"url,omitempty"`
	Command string `json:"command"`
	Undo    string `json:"undo"`
}

// TailscaleHost is Tailscale installed on the host itself.
type TailscaleHost struct {
	Detected bool             `json:"detected"`
	Source   string           `json:"source,omitempty"`
	Node     *TailscaleNode   `json:"node,omitempty"`
	Guide    []TailscaleGuide `json:"guide"`
}

// TailscaleResource mirrors /api/v1/settings/tailscale; the auth key is never in it.
type TailscaleResource struct {
	Mode             string           `json:"mode"`
	Enabled          bool             `json:"enabled"`
	KeySaved         bool             `json:"key_saved"`
	Hostname         string           `json:"hostname,omitempty"`
	Tags             []string         `json:"tags"`
	Status           string           `json:"status"`
	Problem          string           `json:"problem,omitempty"`
	Message          string           `json:"message,omitempty"`
	Commands         []string         `json:"commands,omitempty"`
	Node             *TailscaleNode   `json:"node,omitempty"`
	Serves           []TailscaleServe `json:"serves"`
	DashboardBlocked string           `json:"dashboard_blocked,omitempty"`
	FunnelPorts      []int            `json:"funnel_ports"`
	Host             TailscaleHost    `json:"host"`
}

// UpdateTailscaleRequest changes the connection; nil and empty fields keep what is stored.
type UpdateTailscaleRequest struct {
	Enabled  *bool     `json:"enabled,omitempty"`
	AuthKey  string    `json:"auth_key,omitempty"`
	Hostname *string   `json:"hostname,omitempty"`
	Tags     *[]string `json:"tags,omitempty"`
}

// TailscaleServeRequest publishes the dashboard or an app; port 0 picks one.
type TailscaleServeRequest struct {
	Target        string `json:"target"`
	App           string `json:"app,omitempty"`
	Port          int    `json:"port,omitempty"`
	Public        bool   `json:"public,omitempty"`
	ConfirmPublic bool   `json:"confirm_public,omitempty"`
}

const (
	tailscalePath      = "/api/v1/settings/tailscale"
	tailscaleServePath = tailscalePath + "/serve"
)

func (c *Client) tailscale(ctx context.Context, method, path string, body any) (TailscaleResource, error) {
	// ref: 4d761ea98934
	var out TailscaleResource
	err := c.do(ctx, method, path, body, &out)
	return out, err
}

// GetTailscale calls GET /api/v1/settings/tailscale.
func (c *Client) GetTailscale(ctx context.Context) (TailscaleResource, error) {
	return c.tailscale(ctx, http.MethodGet, tailscalePath, nil)
}

// UpdateTailscale calls PUT /api/v1/settings/tailscale.
func (c *Client) UpdateTailscale(ctx context.Context, req UpdateTailscaleRequest) (TailscaleResource, error) {
	return c.tailscale(ctx, http.MethodPut, tailscalePath, req)
}

// DisconnectTailscale calls DELETE /api/v1/settings/tailscale.
func (c *Client) DisconnectTailscale(ctx context.Context) (TailscaleResource, error) {
	return c.tailscale(ctx, http.MethodDelete, tailscalePath, nil)
}

// ServeTailscale calls PUT /api/v1/settings/tailscale/serve.
func (c *Client) ServeTailscale(ctx context.Context, req TailscaleServeRequest) (TailscaleResource, error) {
	return c.tailscale(ctx, http.MethodPut, tailscaleServePath, req)
}

// UnserveTailscale calls DELETE /api/v1/settings/tailscale/serve; an empty app is the dashboard.
func (c *Client) UnserveTailscale(ctx context.Context, app string) (TailscaleResource, error) {
	path := tailscaleServePath
	if app != "" {
		path += "?app=" + url.QueryEscape(app)
	}
	return c.tailscale(ctx, http.MethodDelete, path, nil)
}
