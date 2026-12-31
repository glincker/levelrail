package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DomainClientCertResource mirrors internal/api's domainClientCertResource.
type DomainClientCertResource struct {
	Domain   string     `json:"domain"`
	Required bool       `json:"required"`
	Subjects []string   `json:"ca_subjects,omitempty"`
	NotAfter *time.Time `json:"ca_not_after,omitempty"`
	Refused  bool       `json:"refused,omitempty"`
	Pending  bool       `json:"pending,omitempty"`
}

// SetDomainClientCertRequest carries public CA certificates in PEM.
type SetDomainClientCertRequest struct {
	CAPEM   string `json:"ca_pem"`
	Confirm bool   `json:"confirm,omitempty"`
}

func domainClientCertPath(name, domain string) string {
	// ref: b8d6ba699174
	return "/api/v1/apps/" + PathEscape(name) + "/domains/" + PathEscape(domain) + "/client-certificate"
}

// GetDomainClientCert reads a domain's client certificate requirement.
func (c *Client) GetDomainClientCert(ctx context.Context, name, domain string) (DomainClientCertResource, error) {
	return getJSON[DomainClientCertResource](ctx, c, domainClientCertPath(name, domain))
}

// SetDomainClientCert requires a client certificate on a domain.
func (c *Client) SetDomainClientCert(ctx context.Context, name, domain string, req SetDomainClientCertRequest) (DomainClientCertResource, error) {
	var out DomainClientCertResource
	err := c.do(ctx, http.MethodPut, domainClientCertPath(name, domain), req, &out)
	return out, err
}

// ClearDomainClientCert removes the requirement.
func (c *Client) ClearDomainClientCert(ctx context.Context, name, domain string) (DomainClientCertResource, error) {
	var out DomainClientCertResource
	err := c.do(ctx, http.MethodDelete, domainClientCertPath(name, domain), nil, &out)
	return out, err
}
