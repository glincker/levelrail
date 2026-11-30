package apiclient

import (
	"context"
	"net/http"
)

// DomainConnectConflict is a record the provider would replace.
type DomainConnectConflict struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DomainConnectStart is the response of the start call. A 409 carries the same shape with NeedsConfirm set.
type DomainConnectStart struct {
	URL          string                  `json:"url,omitempty"`
	ProviderName string                  `json:"provider_name,omitempty"`
	Zone         string                  `json:"zone,omitempty"`
	Host         string                  `json:"host,omitempty"`
	Kind         string                  `json:"kind"`
	IP           string                  `json:"ip,omitempty"`
	NeedsConfirm bool                    `json:"needs_confirm,omitempty"`
	Conflicts    []DomainConnectConflict `json:"conflicts,omitempty"`
}

// DomainConnectStatus is the response of the status call.
type DomainConnectStatus struct {
	Enabled      bool   `json:"enabled"`
	Available    bool   `json:"available"`
	ProviderName string `json:"provider_name,omitempty"`
	Zone         string `json:"zone,omitempty"`
	LastResult   *struct {
		Error string `json:"error,omitempty"`
	} `json:"last_result,omitempty"`
	DNSStatus string `json:"dns_status,omitempty"`
	DNSOK     bool   `json:"dns_ok"`
}

// StartDomainConnect calls POST /api/v1/domains/{domain}/dns/connect/start.
func (c *Client) StartDomainConnect(ctx context.Context, domain, kind string, confirm bool) (DomainConnectStart, error) {
	var out DomainConnectStart
	err := c.do(ctx, http.MethodPost, "/api/v1/domains/"+PathEscape(domain)+"/dns/connect/start", map[string]any{"kind": kind, "confirm": confirm}, &out)
	return out, err
}

// GetDomainConnectStatus calls GET /api/v1/domains/{domain}/dns/connect/status.
func (c *Client) GetDomainConnectStatus(ctx context.Context, domain, kind string) (DomainConnectStatus, error) {
	return getJSON[DomainConnectStatus](ctx, c, "/api/v1/domains/"+PathEscape(domain)+"/dns/connect/status?kind="+kind)
}
