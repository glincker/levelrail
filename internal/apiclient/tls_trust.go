package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

const tlsTrustPath = "/api/v1/tls/trust"

// TLSTrustAnchor mirrors internal/api's tlsTrustAnchor.
type TLSTrustAnchor struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Fingerprint string    `json:"fingerprint"`
	Subject     string    `json:"subject"`
	NotAfter    time.Time `json:"not_after"`
	CreatedAt   time.Time `json:"created_at"`
	CreatedBy   string    `json:"created_by"`
	PEM         string    `json:"pem"`
}

// TLSTrustList mirrors internal/api's tlsTrustListResponse.
type TLSTrustList struct {
	Anchors    []TLSTrustAnchor `json:"anchors"`
	Generation uint64           `json:"generation"`
	BundlePath string           `json:"bundle_path,omitempty"`
}

// AddTLSTrustRequest mirrors internal/api's addTLSTrustRequest.
type AddTLSTrustRequest struct {
	Name   string `json:"name"`
	PEM    string `json:"pem"`
	DryRun bool   `json:"dry_run"`
}

// AddTLSTrustResult mirrors internal/api's addTLSTrustResponse.
type AddTLSTrustResult struct {
	Anchor   TLSTrustAnchor `json:"anchor"`
	DryRun   bool           `json:"dry_run"`
	Warnings []string       `json:"warnings"`
}

// ListTLSTrust calls GET /api/v1/tls/trust.
func (c *Client) ListTLSTrust(ctx context.Context) (TLSTrustList, error) {
	// ref: 3b203a571b10
	var out TLSTrustList
	err := c.do(ctx, http.MethodGet, tlsTrustPath, nil, &out)
	return out, err
}

// AddTLSTrust calls POST /api/v1/tls/trust.
func (c *Client) AddTLSTrust(ctx context.Context, req AddTLSTrustRequest) (AddTLSTrustResult, error) {
	var out AddTLSTrustResult
	err := c.do(ctx, http.MethodPost, tlsTrustPath, req, &out)
	return out, err
}

// DeleteTLSTrust calls DELETE /api/v1/tls/trust/{id}.
func (c *Client) DeleteTLSTrust(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, tlsTrustPath+"/"+url.PathEscape(id), nil, nil)
}

// TLSTrustBundle calls GET /api/v1/tls/trust/bundle.pem.
func (c *Client) TLSTrustBundle(ctx context.Context) ([]byte, error) {
	return c.downloadRaw(ctx, tlsTrustPath+"/bundle.pem")
}
