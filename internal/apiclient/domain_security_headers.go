package apiclient

import (
	"context"
	"net/url"
)

// DomainSecurityHeader is one recommended reply header and, when missing, the command that sets it.
type DomainSecurityHeader struct {
	Name    string `json:"name"`
	Present bool   `json:"present"`
	Command string `json:"command,omitempty"`
}

// DomainSecurityHeaders is the security header report of one domain.
type DomainSecurityHeaders struct {
	Domain  string                 `json:"domain"`
	URL     string                 `json:"url"`
	Checked bool                   `json:"checked"`
	Reason  string                 `json:"reason,omitempty"`
	Status  int                    `json:"status,omitempty"`
	Headers []DomainSecurityHeader `json:"headers"`
}

// GetDomainSecurityHeaders calls GET .../domains/{domain}/security-headers.
func (c *Client) GetDomainSecurityHeaders(ctx context.Context, name, domain string) (DomainSecurityHeaders, error) {
	// ref: d400ae3a40e0
	return getJSON[DomainSecurityHeaders](ctx, c, "/api/v1/apps/"+url.PathEscape(name)+"/domains/"+url.PathEscape(domain)+"/security-headers")
}
