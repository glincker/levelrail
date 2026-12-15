package apiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// DigitalOceanAction mirrors one DigitalOcean action; poll it with GetDigitalOceanAction.
type DigitalOceanAction struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Status       string `json:"status"`
	Started      string `json:"started"`
	Completed    string `json:"completed"`
	ResourceID   string `json:"resource_id"`
	ResourceType string `json:"resource_type"`
}

// DigitalOceanRecord is one DNS record; an unset number stays nil so an update keeps the current value.
type DigitalOceanRecord struct {
	ID       string `json:"id,omitempty"`
	Type     string `json:"type"`
	Name     string `json:"name"`
	Data     string `json:"data"`
	TTL      int    `json:"ttl,omitempty"`
	Priority *int   `json:"priority,omitempty"`
	Port     *int   `json:"port,omitempty"`
	Weight   *int   `json:"weight,omitempty"`
	Flags    *int   `json:"flags,omitempty"`
	Tag      string `json:"tag,omitempty"`
}

// DigitalOceanWrite is the answer of a write: a plan when DryRun is set, else the started actions and the new state.
type DigitalOceanWrite struct {
	DryRun   bool `json:"dry_run"`
	Resource struct {
		Kind   string `json:"kind"`
		ID     string `json:"id"`
		Name   string `json:"name"`
		Domain string `json:"domain,omitempty"`
	} `json:"resource"`
	Current  any  `json:"current,omitempty"`
	Change   any  `json:"change,omitempty"`
	Critical bool `json:"critical,omitempty"`
	StepUp   *struct {
		Required bool   `json:"required"`
		Reason   string `json:"reason"`
	} `json:"step_up,omitempty"`
	Action   *DigitalOceanAction  `json:"action,omitempty"`
	Actions  []DigitalOceanAction `json:"actions,omitempty"`
	Tags     []string             `json:"tags,omitempty"`
	Firewall json.RawMessage      `json:"firewall,omitempty"`
	Record   *DigitalOceanRecord  `json:"record,omitempty"`
}

// DigitalOceanRules holds a firewall rule change; a nil direction stays as it is on the server.
type DigitalOceanRules struct {
	Inbound  json.RawMessage `json:"inbound_rules,omitempty"`
	Outbound json.RawMessage `json:"outbound_rules,omitempty"`
}

func doPath(format string, args ...string) string {
	// ref: 3930dfa4ea90
	esc := make([]any, len(args))
	for i, a := range args {
		esc[i] = url.PathEscape(a)
	}
	return fmt.Sprintf("/api/v1/digitalocean"+format, esc...)
}

// DigitalOceanDropletAction calls POST /api/v1/digitalocean/droplets/{id}/actions/{action}.
func (c *Client) DigitalOceanDropletAction(ctx context.Context, id, action string, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.do(ctx, http.MethodPost, doPath("/droplets/%s/actions/%s", id, action), map[string]bool{"dry_run": dryRun}, &out)
	return out, err
}

// DigitalOceanSnapshotDroplet calls POST /api/v1/digitalocean/droplets/{id}/snapshot.
func (c *Client) DigitalOceanSnapshotDroplet(ctx context.Context, id, name string, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.do(ctx, http.MethodPost, doPath("/droplets/%s/snapshot", id), map[string]any{"name": name, "dry_run": dryRun}, &out)
	return out, err
}

// DigitalOceanSetDropletTags calls PUT /api/v1/digitalocean/droplets/{id}/tags. A 502 error carries the tags the droplet holds now in APIError.Tags.
func (c *Client) DigitalOceanSetDropletTags(ctx context.Context, id string, tags []string, dryRun bool) (DigitalOceanWrite, error) {
	if tags == nil {
		tags = []string{}
	}
	var out DigitalOceanWrite
	err := c.do(ctx, http.MethodPut, doPath("/droplets/%s/tags", id), map[string]any{"tags": tags, "dry_run": dryRun}, &out)
	return out, err
}

// DigitalOceanSetFirewallRules calls PUT /api/v1/digitalocean/firewalls/{id}/rules.
func (c *Client) DigitalOceanSetFirewallRules(ctx context.Context, id string, rules DigitalOceanRules, dryRun bool) (DigitalOceanWrite, error) {
	body := struct {
		DigitalOceanRules
		DryRun bool `json:"dry_run"`
	}{rules, dryRun}
	var out DigitalOceanWrite
	err := c.do(ctx, http.MethodPut, doPath("/firewalls/%s/rules", id), body, &out)
	return out, err
}

type digitalOceanRecordBody struct {
	DigitalOceanRecord
	DryRun bool `json:"dry_run"`
}

// DigitalOceanCreateRecord calls POST /api/v1/digitalocean/domains/{domain}/records.
func (c *Client) DigitalOceanCreateRecord(ctx context.Context, domain string, rec DigitalOceanRecord, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.do(ctx, http.MethodPost, doPath("/domains/%s/records", domain), digitalOceanRecordBody{rec, dryRun}, &out)
	return out, err
}

// DigitalOceanUpdateRecord calls PUT /api/v1/digitalocean/domains/{domain}/records/{id}; fields left empty keep their value.
func (c *Client) DigitalOceanUpdateRecord(ctx context.Context, domain, id string, rec DigitalOceanRecord, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.do(ctx, http.MethodPut, doPath("/domains/%s/records/%s", domain, id), digitalOceanRecordBody{rec, dryRun}, &out)
	return out, err
}

// DigitalOceanDeleteRecord calls DELETE /api/v1/digitalocean/domains/{domain}/records/{id}.
func (c *Client) DigitalOceanDeleteRecord(ctx context.Context, domain, id string, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.do(ctx, http.MethodDelete, doPath("/domains/%s/records/%s", domain, id), map[string]bool{"dry_run": dryRun}, &out)
	return out, err
}

// GetDigitalOceanAction calls GET /api/v1/digitalocean/actions/{id}.
func (c *Client) GetDigitalOceanAction(ctx context.Context, id string) (DigitalOceanAction, error) {
	return getJSON[DigitalOceanAction](ctx, c, doPath("/actions/%s", id))
}
