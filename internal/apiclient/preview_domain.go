package apiclient

import (
	"context"
	"net/http"
)

// PreviewDomainStatus mirrors GET /api/v1/settings/previews/domain/status.
type PreviewDomainStatus struct {
	Domain         string   `json:"domain"`
	Enabled        bool     `json:"enabled"`
	ZoneFound      bool     `json:"zone_found"`
	Zone           string   `json:"zone,omitempty"`
	Provider       string   `json:"provider,omitempty"`
	WildcardRecord bool     `json:"wildcard_record"`
	RecordValue    string   `json:"record_value,omitempty"`
	Certificate    string   `json:"certificate"`
	PrivateTarget  bool     `json:"private_target"`
	PrivateIPMode  string   `json:"private_ip_mode,omitempty"`
	NextActions    []string `json:"next_actions"`
	// NextSteps pairs each next action with a stable id.
	NextSteps []PreviewNextStep `json:"next_steps,omitempty"`
}

// PreviewNextStep is one next action and its stable id.
type PreviewNextStep struct {
	ID     string `json:"id"`
	Action string `json:"action"`
}

// PreviewDomainSetup is the response of the setup call.
type PreviewDomainSetup struct {
	DryRun  bool            `json:"dry_run"`
	Enabled bool            `json:"enabled"`
	Domain  string          `json:"domain"`
	Zone    string          `json:"zone,omitempty"`
	DNS     DomainDNSResult `json:"dns"`
}

// PreviewDomainDisable is the response of the disable call.
type PreviewDomainDisable struct {
	Disabled bool              `json:"disabled"`
	Domain   string            `json:"domain,omitempty"`
	Removed  []DomainDNSResult `json:"removed"`
}

// PreviewDomainStatus calls GET /api/v1/settings/previews/domain/status.
func (c *Client) PreviewDomainStatus(ctx context.Context) (PreviewDomainStatus, error) {
	return getJSON[PreviewDomainStatus](ctx, c, "/api/v1/settings/previews/domain/status")
}

// SetupPreviewDomain calls POST /api/v1/settings/previews/domain/setup.
func (c *Client) SetupPreviewDomain(ctx context.Context, domain string, confirm, replace bool) (PreviewDomainSetup, error) {
	var out PreviewDomainSetup
	body := map[string]any{"domain": domain, "confirm": confirm, "replace": replace}
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/previews/domain/setup", body, &out)
	return out, err
}

// DisablePreviewDomain calls DELETE /api/v1/settings/previews/domain.
func (c *Client) DisablePreviewDomain(ctx context.Context) (PreviewDomainDisable, error) {
	var out PreviewDomainDisable
	err := c.do(ctx, http.MethodDelete, "/api/v1/settings/previews/domain", nil, &out)
	return out, err
}

// PreviewDomainCheckStep is one step of the credential check.
type PreviewDomainCheckStep struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Reason     string `json:"reason"`
	NextAction string `json:"next_action,omitempty"`
}

// PreviewDomainCheck is the response of the check call.
type PreviewDomainCheck struct {
	Domain        string                   `json:"domain"`
	Provider      string                   `json:"provider,omitempty"`
	Zone          string                   `json:"zone,omitempty"`
	OK            bool                     `json:"ok"`
	Steps         []PreviewDomainCheckStep `json:"steps"`
	ZonesSeen     []string                 `json:"zones_seen,omitempty"`
	Warnings      []string                 `json:"warnings,omitempty"`
	LeftoverProbe string                   `json:"leftover_probe,omitempty"`
}

// CheckPreviewDomain calls POST /api/v1/settings/previews/domain/check.
func (c *Client) CheckPreviewDomain(ctx context.Context, domain string) (PreviewDomainCheck, error) {
	var out PreviewDomainCheck
	err := c.do(ctx, http.MethodPost, "/api/v1/settings/previews/domain/check", map[string]any{"domain": domain}, &out)
	return out, err
}
