package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

const tlsLibraryRequestsPath = "/api/v1/tls/library-requests"

// TLSLibraryRequest mirrors internal/api's tlsLibraryRequestResource.
type TLSLibraryRequest struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	SANs            []string `json:"sans"`
	KeyAlgorithm    string   `json:"key_algorithm"`
	Status          string   `json:"status"`
	CSRPEM          string   `json:"csr_pem"`
	CreatedBy       string   `json:"created_by"`
	CreatedAt       string   `json:"created_at"`
	CompletedCertID string   `json:"completed_cert_id,omitempty"`
}

// TLSLibraryRequestList mirrors internal/api's tlsLibraryRequestListResponse.
type TLSLibraryRequestList struct {
	Items []TLSLibraryRequest `json:"items"`
}

// TLSLibraryRequestCreate mirrors internal/api's tlsLibraryRequestCreate.
type TLSLibraryRequestCreate struct {
	Name         string   `json:"name,omitempty"`
	SANs         []string `json:"sans"`
	KeyAlgorithm string   `json:"key_algorithm,omitempty"`
	Organization string   `json:"organization,omitempty"`
	OrgUnit      string   `json:"org_unit,omitempty"`
}

func tlsLibraryRequestPath(id string) string {
	// ref: 650c570861ae
	return tlsLibraryRequestsPath + "/" + url.PathEscape(id)
}

// CreateTLSLibraryRequest calls POST /api/v1/tls/library-requests.
func (c *Client) CreateTLSLibraryRequest(ctx context.Context, req TLSLibraryRequestCreate) (TLSLibraryRequest, error) {
	var out TLSLibraryRequest
	err := c.do(ctx, http.MethodPost, tlsLibraryRequestsPath, req, &out)
	return out, err
}

// ListTLSLibraryRequests calls GET /api/v1/tls/library-requests.
func (c *Client) ListTLSLibraryRequests(ctx context.Context) (TLSLibraryRequestList, error) {
	return getJSON[TLSLibraryRequestList](ctx, c, tlsLibraryRequestsPath)
}

// TLSLibraryRequestCSR calls GET /api/v1/tls/library-requests/{id}/csr.
func (c *Client) TLSLibraryRequestCSR(ctx context.Context, id string) ([]byte, error) {
	return c.downloadRaw(ctx, tlsLibraryRequestPath(id)+"/csr")
}

// CompleteTLSLibraryRequest calls POST /api/v1/tls/library-requests/{id}/complete.
func (c *Client) CompleteTLSLibraryRequest(ctx context.Context, id, cert, chain string) (TLSLibraryCert, error) {
	var out TLSLibraryCert
	err := c.do(ctx, http.MethodPost, tlsLibraryRequestPath(id)+"/complete", map[string]string{"cert": cert, "chain": chain}, &out)
	return out, err
}

// CancelTLSLibraryRequest calls DELETE /api/v1/tls/library-requests/{id}.
func (c *Client) CancelTLSLibraryRequest(ctx context.Context, id string) error {
	return c.del(ctx, tlsLibraryRequestPath(id))
}

// DeleteTLSLibraryRequest calls DELETE /api/v1/tls/library-requests/{id}/record.
func (c *Client) DeleteTLSLibraryRequest(ctx context.Context, id string) error {
	return c.del(ctx, tlsLibraryRequestPath(id)+"/record")
}
