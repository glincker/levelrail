package apiclient

import (
	"context"
	"net/url"
)

// InternalCA mirrors internal/api's internalCAResponse.
type InternalCA struct {
	PEM         string   `json:"pem"`
	Fingerprint string   `json:"fingerprint_sha256"`
	Subject     string   `json:"subject"`
	NotAfter    string   `json:"not_after"`
	Hosts       []string `json:"hosts"`
}

// GetInternalCA fetches the root certificate of the built-in authority for internal names.
func (c *Client) GetInternalCA(ctx context.Context) (InternalCA, error) {
	// ref: 246bf8682d71
	return getJSON[InternalCA](ctx, c, "/api/v1/tls/internal-ca")
}

// InternalCALink holds server paths a phone can open without signing in, until ExpiresAt.
type InternalCALink struct {
	ProfilePath     string `json:"profile_path"`
	CertificatePath string `json:"certificate_path"`
	DashboardURL    string `json:"dashboard_url,omitempty"`
	ExpiresAt       string `json:"expires_at"`
}

// GetInternalCALink fetches short-lived links to the internal CA certificate.
func (c *Client) GetInternalCALink(ctx context.Context) (InternalCALink, error) {
	return getJSON[InternalCALink](ctx, c, "/api/v1/tls/internal-ca/link")
}

// DownloadInternalCAFile fetches the certificate as "cer" or as an Apple "mobileconfig" profile.
func (c *Client) DownloadInternalCAFile(ctx context.Context, format string) ([]byte, error) {
	return c.downloadRaw(ctx, "/api/v1/tls/internal-ca/file?format="+url.QueryEscape(format))
}
