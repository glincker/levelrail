package apiclient

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// HetznerAction mirrors one Hetzner action; poll it with GetHetznerAction.
type HetznerAction struct {
	ID       string `json:"id"`
	Command  string `json:"command"`
	Status   string `json:"status"`
	Progress int    `json:"progress"`
	Started  string `json:"started"`
	Finished string `json:"finished"`
	Error    *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// HetznerFirewallRule is one firewall rule.
type HetznerFirewallRule struct {
	Direction      string   `json:"direction"`
	Protocol       string   `json:"protocol"`
	Port           string   `json:"port,omitempty"`
	SourceIPs      []string `json:"source_ips"`
	DestinationIPs []string `json:"destination_ips"`
	Description    string   `json:"description,omitempty"`
}

// HetznerWrite is the answer of a Hetzner write: a plan when DryRun is set, else the started actions.
type HetznerWrite struct {
	DryRun   bool `json:"dry_run"`
	Resource struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"resource"`
	Current  any  `json:"current,omitempty"`
	Change   any  `json:"change,omitempty"`
	Critical bool `json:"critical,omitempty"`
	StepUp   *struct {
		Required bool   `json:"required"`
		Reason   string `json:"reason"`
	} `json:"step_up,omitempty"`
	Action  *HetznerAction    `json:"action,omitempty"`
	Actions []HetznerAction   `json:"actions,omitempty"`
	Labels  map[string]string `json:"labels,omitempty"`
}

// HetznerServerAction calls POST /api/v1/hetzner/servers/{id}/actions/{action}.
func (c *Client) HetznerServerAction(ctx context.Context, id, action string, dryRun bool) (HetznerWrite, error) {
	// ref: edc95aca1c06
	var out HetznerWrite
	err := c.do(ctx, http.MethodPost, fmt.Sprintf("/api/v1/hetzner/servers/%s/actions/%s", url.PathEscape(id), url.PathEscape(action)), map[string]bool{"dry_run": dryRun}, &out)
	return out, err
}

// HetznerSetServerLabels calls PATCH /api/v1/hetzner/servers/{id}/labels.
func (c *Client) HetznerSetServerLabels(ctx context.Context, id string, labels map[string]string, dryRun bool) (HetznerWrite, error) {
	var out HetznerWrite
	err := c.do(ctx, http.MethodPatch, fmt.Sprintf("/api/v1/hetzner/servers/%s/labels", url.PathEscape(id)), map[string]any{"labels": labels, "dry_run": dryRun}, &out)
	return out, err
}

// HetznerSetFirewallRules calls PUT /api/v1/hetzner/firewalls/{id}/rules.
func (c *Client) HetznerSetFirewallRules(ctx context.Context, id string, rules []HetznerFirewallRule, dryRun bool) (HetznerWrite, error) {
	var out HetznerWrite
	err := c.do(ctx, http.MethodPut, fmt.Sprintf("/api/v1/hetzner/firewalls/%s/rules", url.PathEscape(id)), map[string]any{"rules": rules, "dry_run": dryRun}, &out)
	return out, err
}

// HetznerDeleteServer calls DELETE /api/v1/hetzner/servers/{id}.
func (c *Client) HetznerDeleteServer(ctx context.Context, id, confirm string, dryRun bool) (HetznerWrite, error) {
	var out HetznerWrite
	err := c.do(ctx, http.MethodDelete, fmt.Sprintf("/api/v1/hetzner/servers/%s", url.PathEscape(id)), map[string]any{"confirm": confirm, "dry_run": dryRun}, &out)
	return out, err
}

// GetHetznerAction calls GET /api/v1/hetzner/actions/{id}.
func (c *Client) GetHetznerAction(ctx context.Context, id string) (HetznerAction, error) {
	return getJSON[HetznerAction](ctx, c, fmt.Sprintf("/api/v1/hetzner/actions/%s", url.PathEscape(id)))
}
