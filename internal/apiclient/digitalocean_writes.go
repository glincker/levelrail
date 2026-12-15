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

func doPath(format string, args ...string) (string, error) {
	// ref: 3930dfa4ea90
	esc := make([]any, len(args))
	for i, a := range args {
		// PathEscape keeps dot segments, and a path-cleaning proxy would turn them into another route.
		if a == "" || a == "." || a == ".." {
			return "", fmt.Errorf("invalid path argument %q", a)
		}
		esc[i] = url.PathEscape(a)
	}
	return fmt.Sprintf("/api/v1/digitalocean"+format, esc...), nil
}

// doCall sends one DigitalOcean hub request after validating the path arguments.
func (c *Client) doCall(ctx context.Context, method string, body, out any, format string, args ...string) error {
	path, err := doPath(format, args...)
	if err != nil {
		return err
	}
	return c.do(ctx, method, path, body, out)
}

// DigitalOceanDropletAction calls POST /api/v1/digitalocean/droplets/{id}/actions/{action}.
func (c *Client) DigitalOceanDropletAction(ctx context.Context, id, action string, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.doCall(ctx, http.MethodPost, map[string]bool{"dry_run": dryRun}, &out, "/droplets/%s/actions/%s", id, action)
	return out, err
}

// DigitalOceanSnapshotDroplet calls POST /api/v1/digitalocean/droplets/{id}/snapshot.
func (c *Client) DigitalOceanSnapshotDroplet(ctx context.Context, id, name string, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.doCall(ctx, http.MethodPost, map[string]any{"name": name, "dry_run": dryRun}, &out, "/droplets/%s/snapshot", id)
	return out, err
}

// DigitalOceanSetDropletTags calls PUT /api/v1/digitalocean/droplets/{id}/tags. A 502 error carries the tags the droplet holds now in APIError.Tags.
func (c *Client) DigitalOceanSetDropletTags(ctx context.Context, id string, tags []string, dryRun bool) (DigitalOceanWrite, error) {
	if tags == nil {
		tags = []string{}
	}
	var out DigitalOceanWrite
	err := c.doCall(ctx, http.MethodPut, map[string]any{"tags": tags, "dry_run": dryRun}, &out, "/droplets/%s/tags", id)
	return out, err
}

// DigitalOceanSetFirewallRules calls PUT /api/v1/digitalocean/firewalls/{id}/rules.
func (c *Client) DigitalOceanSetFirewallRules(ctx context.Context, id string, rules DigitalOceanRules, dryRun bool) (DigitalOceanWrite, error) {
	body := struct {
		DigitalOceanRules
		DryRun bool `json:"dry_run"`
	}{rules, dryRun}
	var out DigitalOceanWrite
	err := c.doCall(ctx, http.MethodPut, body, &out, "/firewalls/%s/rules", id)
	return out, err
}

type digitalOceanRecordBody struct {
	DigitalOceanRecord
	DryRun bool `json:"dry_run"`
}

// DigitalOceanCreateRecord calls POST /api/v1/digitalocean/domains/{domain}/records.
func (c *Client) DigitalOceanCreateRecord(ctx context.Context, domain string, rec DigitalOceanRecord, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.doCall(ctx, http.MethodPost, digitalOceanRecordBody{rec, dryRun}, &out, "/domains/%s/records", domain)
	return out, err
}

// DigitalOceanUpdateRecord calls PUT /api/v1/digitalocean/domains/{domain}/records/{id}; fields left empty keep their value.
func (c *Client) DigitalOceanUpdateRecord(ctx context.Context, domain, id string, rec DigitalOceanRecord, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.doCall(ctx, http.MethodPut, digitalOceanRecordBody{rec, dryRun}, &out, "/domains/%s/records/%s", domain, id)
	return out, err
}

// DigitalOceanDeleteRecord calls DELETE /api/v1/digitalocean/domains/{domain}/records/{id}.
func (c *Client) DigitalOceanDeleteRecord(ctx context.Context, domain, id string, dryRun bool) (DigitalOceanWrite, error) {
	var out DigitalOceanWrite
	err := c.doCall(ctx, http.MethodDelete, map[string]bool{"dry_run": dryRun}, &out, "/domains/%s/records/%s", domain, id)
	return out, err
}

// GetDigitalOceanAction calls GET /api/v1/digitalocean/actions/{id}.
func (c *Client) GetDigitalOceanAction(ctx context.Context, id string) (DigitalOceanAction, error) {
	path, err := doPath("/actions/%s", id)
	if err != nil {
		return DigitalOceanAction{}, err
	}
	return getJSON[DigitalOceanAction](ctx, c, path)
}
