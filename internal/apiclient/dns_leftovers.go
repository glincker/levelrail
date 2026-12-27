package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// DNSLeftover is one address record and whether anything answers for it.
type DNSLeftover struct {
	Name      string   `json:"name"`
	FQDN      string   `json:"fqdn"`
	Type      string   `json:"type"`
	Values    []string `json:"values"`
	Group     string   `json:"group"`
	Reason    string   `json:"reason"`
	UsedBy    string   `json:"used_by,omitempty"`
	App       string   `json:"app,omitempty"`
	Deletable bool     `json:"deletable"`
}

// DNSLeftovers is GET /api/v1/dns/zones/{zone}/leftovers.
type DNSLeftovers struct {
	Zone            string   `json:"zone"`
	Provider        string   `json:"provider"`
	AddressKnown    bool     `json:"address_known"`
	PublicAddresses []string `json:"public_addresses"`
	Restricted      bool     `json:"restricted"`
	// ReferencesChecked false means nothing is offered for deletion.
	ReferencesChecked bool `json:"references_checked"`
	// ZoneIsBase means every name of the zone counts as in use.
	ZoneIsBase bool `json:"zone_is_base"`
	// ReleasedChecked false means deleted servers were not read.
	ReleasedChecked bool          `json:"released_checked"`
	Records         []DNSLeftover `json:"records"`
}

// DNSLeftoverRef names a record with the values the caller saw.
type DNSLeftoverRef struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

// DNSLeftoverResult is the outcome for one record.
type DNSLeftoverResult struct {
	Name   string   `json:"name"`
	Type   string   `json:"type"`
	Values []string `json:"values"`
	Result string   `json:"result"`
	Error  string   `json:"error,omitempty"`
}

// DNSLeftoverDeletion is the answer of the delete route.
type DNSLeftoverDeletion struct {
	Zone    string              `json:"zone"`
	Deleted int                 `json:"deleted"`
	Results []DNSLeftoverResult `json:"results"`
}

// ListDNSLeftovers calls GET /api/v1/dns/zones/{zone}/leftovers.
func (c *Client) ListDNSLeftovers(ctx context.Context, provider, zone string) (DNSLeftovers, error) {
	// ref: 821c5f495d96
	return getJSON[DNSLeftovers](ctx, c, dnsPath(provider, zonePath(zone, "/leftovers"), url.Values{}))
}

// DeleteDNSLeftovers calls POST /api/v1/dns/zones/{zone}/leftovers/delete.
func (c *Client) DeleteDNSLeftovers(ctx context.Context, provider, zone string, records []DNSLeftoverRef) (DNSLeftoverDeletion, error) {
	var out DNSLeftoverDeletion
	err := c.do(ctx, http.MethodPost, dnsPath(provider, zonePath(zone, "/leftovers/delete"), url.Values{}), map[string]any{"records": records}, &out)
	return out, err
}
