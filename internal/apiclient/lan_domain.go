package apiclient

import (
	"context"
	"net/http"
)

const lanDomainPath = "/api/v1/settings/ingress/lan"

// LANDomainStatus mirrors GET /api/v1/settings/ingress/lan.
type LANDomainStatus struct {
	Domain         string   `json:"domain"`
	Enabled        bool     `json:"enabled"`
	Address        string   `json:"address,omitempty"`
	AddressAuto    bool     `json:"address_auto"`
	Provider       string   `json:"provider,omitempty"`
	Zone           string   `json:"zone,omitempty"`
	WildcardRecord bool     `json:"wildcard_record"`
	RecordValue    string   `json:"record_value,omitempty"`
	Certificate    string   `json:"certificate"`
	NextActions    []string `json:"next_actions"`
}

// LANDomainSetup is the response of the setup call.
type LANDomainSetup struct {
	DryRun  bool            `json:"dry_run"`
	Enabled bool            `json:"enabled"`
	Domain  string          `json:"domain"`
	Address string          `json:"address"`
	DNS     DomainDNSResult `json:"dns"`
}

// LANDomainDisable is the response of the disable call.
type LANDomainDisable struct {
	Disabled bool              `json:"disabled"`
	Domain   string            `json:"domain,omitempty"`
	Removed  []DomainDNSResult `json:"removed"`
}

// LANDomainStatus calls GET /api/v1/settings/ingress/lan.
func (c *Client) LANDomainStatus(ctx context.Context) (LANDomainStatus, error) {
	// ref: 2f9799c28545
	return getJSON[LANDomainStatus](ctx, c, lanDomainPath)
}

// SetupLANDomain calls POST /api/v1/settings/ingress/lan/setup.
func (c *Client) SetupLANDomain(ctx context.Context, domain, address string, confirm, replace bool) (LANDomainSetup, error) {
	var out LANDomainSetup
	body := map[string]any{"domain": domain, "address": address, "confirm": confirm, "replace": replace}
	err := c.do(ctx, http.MethodPost, lanDomainPath+"/setup", body, &out)
	return out, err
}

// DisableLANDomain calls DELETE /api/v1/settings/ingress/lan.
func (c *Client) DisableLANDomain(ctx context.Context) (LANDomainDisable, error) {
	var out LANDomainDisable
	err := c.do(ctx, http.MethodDelete, lanDomainPath, nil, &out)
	return out, err
}
