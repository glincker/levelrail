package apiclient

import (
	"context"
	"net/http"
	"time"
)

// StatusPageDomain mirrors internal/api's statusDomainResource.
type StatusPageDomain struct {
	Host    string                 `json:"host"`
	Enabled bool                   `json:"enabled"`
	Ready   bool                   `json:"ready"`
	URL     string                 `json:"url,omitempty"`
	Route   StatusPageDomainRoute  `json:"route"`
	DNS     *StatusPageDomainDNS   `json:"dns,omitempty"`
	TLS     *StatusPageDomainCert  `json:"certificate,omitempty"`
	HTTP    *StatusPageDomainProbe `json:"http,omitempty"`
}

// StatusPageDomainRoute is whether the ingress can route the host: unset, off, ok or conflict.
type StatusPageDomainRoute struct {
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
}

// StatusPageDomainDNS is the live record state and the record to add.
type StatusPageDomainDNS struct {
	Status          string             `json:"status"`
	Resolved        []string           `json:"resolved,omitempty"`
	Record          *DNSRecordResource `json:"record,omitempty"`
	WildcardCovered bool               `json:"wildcard_covered"`
	WildcardName    string             `json:"wildcard_name,omitempty"`
	Provider        string             `json:"provider,omitempty"`
	Zone            string             `json:"zone,omitempty"`
	CanApply        bool               `json:"can_apply"`
	Message         string             `json:"message,omitempty"`
}

// StatusPageDomainCert is the certificate state: off, upstream, pending, issued or failed.
type StatusPageDomainCert struct {
	State       string                    `json:"state"`
	Issuer      string                    `json:"issuer,omitempty"`
	NotAfter    *time.Time                `json:"not_after,omitempty"`
	DaysLeft    *int                      `json:"days_left,omitempty"`
	Error       string                    `json:"error,omitempty"`
	Explanation string                    `json:"explanation,omitempty"`
	Hint        string                    `json:"hint,omitempty"`
	Uploaded    bool                      `json:"uploaded"`
	Renewable   bool                      `json:"renewable"`
	NextSafeAt  *time.Time                `json:"next_safe_at,omitempty"`
	Wildcard    *StatusPageDomainWildcard `json:"wildcard,omitempty"`
}

// StatusPageDomainWildcard is a stored wildcard certificate covering the host.
type StatusPageDomainWildcard struct {
	Domain   string    `json:"domain"`
	NotAfter time.Time `json:"not_after"`
	Used     bool      `json:"used"`
	Note     string    `json:"note"`
}

// StatusPageDomainProbe is the HTTPS reachability result: ok, failed or skipped.
type StatusPageDomainProbe struct {
	State      string `json:"state"`
	StatusCode int    `json:"status_code,omitempty"`
	Message    string `json:"message,omitempty"`
}

// StatusPageDomain calls GET /api/v1/status-page/domain; refresh skips the short DNS cache.
func (c *Client) StatusPageDomain(ctx context.Context, refresh bool) (StatusPageDomain, error) {
	// ref: d2c7477f9ba8
	path := "/api/v1/status-page/domain"
	if refresh {
		path += "?refresh=true"
	}
	return getJSON[StatusPageDomain](ctx, c, path)
}

// StatusPageDomainDNS calls POST /api/v1/status-page/domain/dns; without confirm it only previews.
func (c *Client) StatusPageDomainDNS(ctx context.Context, confirm, replace bool) (DomainDNSResult, error) {
	var out DomainDNSResult
	err := c.do(ctx, http.MethodPost, "/api/v1/status-page/domain/dns", map[string]bool{"confirm": confirm, "replace": replace}, &out)
	return out, err
}

// RenewStatusPageCertificate calls POST /api/v1/status-page/domain/cert/renew.
func (c *Client) RenewStatusPageCertificate(ctx context.Context, reason string) (RenewCertificateResource, error) {
	var out RenewCertificateResource
	var body any
	if reason != "" {
		body = map[string]string{"reason": reason}
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/status-page/domain/cert/renew", body, &out)
	return out, err
}
