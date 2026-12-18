package apiclient

import (
	"context"
	"net/http"
)

// TLSDashboardCertRequest is the body of POST /api/v1/tls/library/{id}/dashboard.
type TLSDashboardCertRequest struct {
	// Domain is the dashboard host to serve; empty lets the server pick one the certificate covers.
	Domain string `json:"domain,omitempty"`
	DryRun bool   `json:"dry_run,omitempty"`
	// SwapCheck false skips the handshake check and automatic rollback.
	SwapCheck *bool `json:"swap_check,omitempty"`
}

// TLSDashboardCert mirrors internal/api's tlsDashboardCertResponse.
type TLSDashboardCert struct {
	Domain         string               `json:"domain"`
	PreviousDomain string               `json:"previous_domain,omitempty"`
	CertID         string               `json:"cert_id"`
	CertName       string               `json:"cert_name"`
	DryRun         bool                 `json:"dry_run,omitempty"`
	SwapCheck      []TLSLibrarySwapHost `json:"swap_check,omitempty"`
	SwapWarning    string               `json:"swap_warning,omitempty"`
}

// UseTLSLibraryForDashboard serves a library certificate on the dashboard host.
func (c *Client) UseTLSLibraryForDashboard(ctx context.Context, id string, req TLSDashboardCertRequest) (TLSDashboardCert, error) {
	// ref: 9426e3c9e34a
	var out TLSDashboardCert
	err := c.do(ctx, http.MethodPost, tlsLibraryCertPath(id)+"/dashboard", req, &out)
	return out, err
}
