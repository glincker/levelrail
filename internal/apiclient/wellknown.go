package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DomainWellKnownFile is one security.txt or app link file of a domain.
type DomainWellKnownFile struct {
	Kind      string     `json:"kind"`
	Content   string     `json:"content"`
	URL       string     `json:"url"`
	UpdatedAt time.Time  `json:"updated_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	Expired   bool       `json:"expired,omitempty"`
}

// DomainWellKnownResource lists a domain's files and the size limit.
type DomainWellKnownResource struct {
	Domain   string                `json:"domain"`
	MaxBytes int                   `json:"max_bytes"`
	Files    []DomainWellKnownFile `json:"files"`
}

// SetDomainWellKnownRequest is the body of a file upload.
type SetDomainWellKnownRequest struct {
	Content string `json:"content"`
}

func domainWellKnownPath(name, domain string) string {
	// ref: b9e8cc52ac56
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/well-known"
}

// GetDomainWellKnown calls GET /api/v1/apps/{name}/domains/{domain}/well-known.
func (c *Client) GetDomainWellKnown(ctx context.Context, name, domain string) (DomainWellKnownResource, error) {
	var out DomainWellKnownResource
	err := c.do(ctx, http.MethodGet, domainWellKnownPath(name, domain), nil, &out)
	return out, err
}

// SetDomainWellKnown calls PUT .../well-known/{kind}.
func (c *Client) SetDomainWellKnown(ctx context.Context, name, domain, kind, content string) (DomainWellKnownResource, error) {
	var out DomainWellKnownResource
	err := c.do(ctx, http.MethodPut, domainWellKnownPath(name, domain)+"/"+PathEscape(kind), SetDomainWellKnownRequest{Content: content}, &out)
	return out, err
}

// DeleteDomainWellKnown calls DELETE .../well-known/{kind}.
func (c *Client) DeleteDomainWellKnown(ctx context.Context, name, domain, kind string) (DomainWellKnownResource, error) {
	var out DomainWellKnownResource
	err := c.do(ctx, http.MethodDelete, domainWellKnownPath(name, domain)+"/"+PathEscape(kind), nil, &out)
	return out, err
}
