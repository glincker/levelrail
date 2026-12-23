package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareTunnelConnector is one cloudflared process connected to a tunnel.
type CloudflareTunnelConnector struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	OriginIP string `json:"origin_ip"`
	Arch     string `json:"arch"`
	Colo     string `json:"colo"`
	OpenedAt string `json:"opened_at"`
}

// CloudflareTunnelHostname is one public route of a tunnel.
type CloudflareTunnelHostname struct {
	Hostname    string `json:"hostname"`
	Service     string `json:"service"`
	Path        string `json:"path,omitempty"`
	ZoneID      string `json:"zone_id"`
	DNSRecordID string `json:"dns_record_id,omitempty"`
	CNAMEOK     bool   `json:"cname_ok"`
}

// CloudflareTunnel mirrors one tunnel of GET /api/v1/cloudflare/tunnels.
type CloudflareTunnel struct {
	ID         string                      `json:"id"`
	Name       string                      `json:"name"`
	Status     string                      `json:"status"`
	CreatedAt  string                      `json:"created_at"`
	Managed    bool                        `json:"managed"`
	Connectors []CloudflareTunnelConnector `json:"connectors"`
	Hostnames  []CloudflareTunnelHostname  `json:"hostnames"`
}

// CloudflareTunnelRun holds the connector start commands. They carry the token.
type CloudflareTunnelRun struct {
	Docker    string `json:"docker"`
	Systemd   string `json:"systemd"`
	Levelrail string `json:"levelrail"`
	ShownOnce bool   `json:"shown_once"`
}

// CloudflareTunnelCreated is the answer of a tunnel create; a dry run fills Plan only.
type CloudflareTunnelCreated struct {
	Tunnel CloudflareTunnel      `json:"tunnel"`
	Run    CloudflareTunnelRun   `json:"run"`
	Plan   *CloudflareTunnelPlan `json:"plan,omitempty"`
}

// CloudflareTunnelPlan is the plan of a dry run.
type CloudflareTunnelPlan struct {
	Resource string         `json:"resource"`
	ID       string         `json:"id"`
	Action   string         `json:"action"`
	Before   map[string]any `json:"before"`
	After    map[string]any `json:"after"`
	Critical bool           `json:"critical"`
	Reason   string         `json:"reason,omitempty"`
}

// CloudflareTunnelRoute is one wanted hostname route.
type CloudflareTunnelRoute struct {
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
	Path     string `json:"path,omitempty"`
}

// CloudflareTunnelHostnamesRequest is the body of PUT .../tunnels/{id}/hostnames.
type CloudflareTunnelHostnamesRequest struct {
	Hostnames []CloudflareTunnelRoute `json:"hostnames"`
	AutoCNAME bool                    `json:"auto_cname"`
	DryRun    bool                    `json:"dry_run,omitempty"`
}

// CloudflareTunnelDiff is one change of a hostname update.
type CloudflareTunnelDiff struct {
	Op       string `json:"op"`
	Hostname string `json:"hostname"`
	Service  string `json:"service"`
}

// CloudflareTunnelHostnamesResult is the answer of a hostname update: a dry run fills Plan and Diff, an apply fills Tunnel.
type CloudflareTunnelHostnamesResult struct {
	Plan     *CloudflareTunnelPlan  `json:"plan,omitempty"`
	Diff     []CloudflareTunnelDiff `json:"diff,omitempty"`
	Critical bool                   `json:"critical"`
	Tunnel   *CloudflareTunnel      `json:"tunnel,omitempty"`
}

// CloudflareTunnelDeleteResult is the answer of a delete; a dry run fills Plan and CNAMEs.
type CloudflareTunnelDeleteResult struct {
	ID            string                `json:"id,omitempty"`
	Deleted       bool                  `json:"deleted"`
	RemovedCNAMEs []string              `json:"removed_cnames,omitempty"`
	Plan          *CloudflareTunnelPlan `json:"plan,omitempty"`
	CNAMEs        []CloudflareDNSRecord `json:"cnames,omitempty"`
	Critical      bool                  `json:"critical"`
}

// CloudflareTunnelStatus is the answer of GET .../tunnels/{id}/status.
type CloudflareTunnelStatus struct {
	Status     string                      `json:"status"`
	Connectors []CloudflareTunnelConnector `json:"connectors"`
	CheckedAt  string                      `json:"checked_at"`
}

func cloudflareTunnelPath(id, tail string) string {
	// ref: c1a6d75dc047
	p := "/api/v1/cloudflare/tunnels"
	if id != "" {
		p += "/" + url.PathEscape(id)
	}
	return p + tail
}

// ListCloudflareTunnels calls GET /api/v1/cloudflare/tunnels.
func (c *Client) ListCloudflareTunnels(ctx context.Context) ([]CloudflareTunnel, error) {
	out, err := getJSON[struct {
		Tunnels []CloudflareTunnel `json:"tunnels"`
	}](ctx, c, cloudflareTunnelPath("", ""))
	return out.Tunnels, err
}

// CreateCloudflareTunnel calls POST /api/v1/cloudflare/tunnels.
func (c *Client) CreateCloudflareTunnel(ctx context.Context, name string, dry bool) (CloudflareTunnelCreated, error) {
	var out CloudflareTunnelCreated
	err := c.do(ctx, http.MethodPost, cloudflareTunnelPath("", ""), map[string]any{"name": name, "dry_run": dry}, &out)
	return out, err
}

// CloudflareTunnelRunCommands calls GET /api/v1/cloudflare/tunnels/{id}/run; it needs step-up.
func (c *Client) CloudflareTunnelRunCommands(ctx context.Context, id string) (CloudflareTunnelRun, error) {
	out, err := getJSON[struct {
		Run CloudflareTunnelRun `json:"run"`
	}](ctx, c, cloudflareTunnelPath(id, "/run"))
	return out.Run, err
}

// CloudflareLocalConnector is the answer of PUT /api/v1/cloudflare/local-connector.
type CloudflareLocalConnector struct {
	TunnelID string `json:"tunnel_id"`
	Enabled  bool   `json:"enabled"`
}

// RunCloudflareTunnelHere starts a tunnel on this server's connector; it needs step-up, and replace over another tunnel.
func (c *Client) RunCloudflareTunnelHere(ctx context.Context, id string, replace bool) (CloudflareLocalConnector, error) {
	var out CloudflareLocalConnector
	err := c.do(ctx, http.MethodPut, "/api/v1/cloudflare/local-connector", map[string]any{"tunnel_id": id, "replace": replace}, &out)
	return out, err
}

// DeleteCloudflareTunnel calls DELETE /api/v1/cloudflare/tunnels/{id}; force drops live connectors, dry only plans.
func (c *Client) DeleteCloudflareTunnel(ctx context.Context, id string, force, dry bool) (CloudflareTunnelDeleteResult, error) {
	q := url.Values{}
	if force {
		q.Set("force", "true")
	}
	if dry {
		q.Set("dry_run", "true")
	}
	p := cloudflareTunnelPath(id, "")
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	var out CloudflareTunnelDeleteResult
	err := c.do(ctx, http.MethodDelete, p, nil, &out)
	return out, err
}

// SetCloudflareTunnelHostnames calls PUT /api/v1/cloudflare/tunnels/{id}/hostnames.
func (c *Client) SetCloudflareTunnelHostnames(ctx context.Context, id string, req CloudflareTunnelHostnamesRequest) (CloudflareTunnelHostnamesResult, error) {
	var out CloudflareTunnelHostnamesResult
	err := c.do(ctx, http.MethodPut, cloudflareTunnelPath(id, "/hostnames"), req, &out)
	return out, err
}

// CloudflareTunnelStatus calls GET /api/v1/cloudflare/tunnels/{id}/status.
func (c *Client) CloudflareTunnelStatus(ctx context.Context, id string) (CloudflareTunnelStatus, error) {
	return getJSON[CloudflareTunnelStatus](ctx, c, cloudflareTunnelPath(id, "/status"))
}
