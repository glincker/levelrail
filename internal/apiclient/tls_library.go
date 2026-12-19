package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

const tlsLibraryPath = "/api/v1/tls/library"

// TLSLibraryCert mirrors internal/api's tlsLibraryCertResource.
type TLSLibraryCert struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Status        string   `json:"status"`
	ActiveVersion int      `json:"active_version"`
	SANs          []string `json:"sans"`
	Issuer        string   `json:"issuer"`
	NotBefore     string   `json:"not_before"`
	NotAfter      string   `json:"not_after"`
	DaysLeft      int      `json:"days_left"`
	Expired       bool     `json:"expired"`
	Fingerprint   string   `json:"fingerprint"`
	CreatedAt     string   `json:"created_at"`
	CreatedBy     string   `json:"created_by"`
	ServedHosts   []string `json:"served_hosts"`
	// NoLongerCovered is set by a replace that stops serving hosts.
	NoLongerCovered []string `json:"no_longer_covered,omitempty"`
	// SwapCheck and SwapWarning report the handshake check after a replace or rollback.
	SwapCheck   []TLSLibrarySwapHost `json:"swap_check,omitempty"`
	SwapWarning string               `json:"swap_warning,omitempty"`
}

// TLSLibrarySwapHost mirrors internal/api's tlsSwapHostResult.
type TLSLibrarySwapHost struct {
	Host   string `json:"host"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// TLSLibraryRollback mirrors internal/api's tlsLibraryRollbackRequest.
type TLSLibraryRollback struct {
	Version          int   `json:"version"`
	DryRun           bool  `json:"dry_run,omitempty"`
	ConfirmLostHosts bool  `json:"confirm_lost_hosts,omitempty"`
	SwapCheck        *bool `json:"swap_check,omitempty"`
}

// TLSLibraryList mirrors internal/api's tlsLibraryListResponse.
type TLSLibraryList struct {
	Items         []TLSLibraryCert `json:"items"`
	DashboardHost string           `json:"dashboard_host,omitempty"`
}

// TLSLibraryVersion mirrors internal/api's tlsLibraryVersionResource.
type TLSLibraryVersion struct {
	Version     int      `json:"version"`
	Active      bool     `json:"active"`
	SANs        []string `json:"sans"`
	Issuer      string   `json:"issuer"`
	NotBefore   string   `json:"not_before"`
	NotAfter    string   `json:"not_after"`
	Expired     bool     `json:"expired"`
	Fingerprint string   `json:"fingerprint"`
	CreatedAt   string   `json:"created_at"`
}

// TLSLibraryVersions mirrors internal/api's tlsLibraryVersionsResponse.
type TLSLibraryVersions struct {
	CertID   string              `json:"cert_id"`
	Versions []TLSLibraryVersion `json:"versions"`
}

// TLSLibraryUpload mirrors internal/api's tlsLibraryUploadRequest. Key is input only.
type TLSLibraryUpload struct {
	Name   string `json:"name"`
	Cert   string `json:"cert"`
	Chain  string `json:"chain"`
	Key    string `json:"key"`
	CertID string `json:"cert_id,omitempty"`
	DryRun bool   `json:"dry_run,omitempty"`
	// ConfirmLostHosts accepts a replacement that stops serving hosts.
	ConfirmLostHosts bool `json:"confirm_lost_hosts,omitempty"`
	// SwapCheck false skips the handshake check after a replace.
	SwapCheck *bool `json:"swap_check,omitempty"`
}

// TLSLibraryReport is the part of the validation report the CLI shows.
type TLSLibraryReport struct {
	KeyMatches     bool     `json:"key_matches"`
	ChainReordered bool     `json:"chain_reordered"`
	ChainLength    int      `json:"chain_length"`
	Trusted        bool     `json:"trusted"`
	TrustProblem   string   `json:"trust_problem,omitempty"`
	Issuer         string   `json:"issuer,omitempty"`
	NotAfter       string   `json:"not_after"`
	DaysLeft       int      `json:"days_left"`
	Expired        bool     `json:"expired"`
	SANs           []string `json:"sans"`
	Errors         []string `json:"errors"`
	Warnings       []string `json:"warnings"`
}

// TLSLibraryImpact is which hosts an upload would change.
type TLSLibraryImpact struct {
	NewlyCovered []string `json:"newly_covered"`
	Shadowed     []string `json:"shadowed_by_app_upload"`
	// NoLongerCovered are hosts a replacement would stop serving.
	NoLongerCovered  []string `json:"no_longer_covered"`
	MovesToAutomatic []string `json:"moves_to_automatic"`
	Changes          []struct {
		Host         string `json:"host"`
		CertID       string `json:"cert_id"`
		FromIssuer   string `json:"from_issuer"`
		ToIssuer     string `json:"to_issuer"`
		ChainChanged bool   `json:"chain_changed"`
	} `json:"chain_or_issuer_changes"`
	Conflicts []struct {
		Host   string `json:"host"`
		CertID string `json:"cert_id"`
		Wins   bool   `json:"wins"`
	} `json:"conflicts"`
}

// TLSLibraryValidation mirrors internal/api's tlsLibraryValidationResponse.
type TLSLibraryValidation struct {
	Valid  bool             `json:"valid"`
	DryRun bool             `json:"dry_run"`
	Report TLSLibraryReport `json:"report"`
	Impact TLSLibraryImpact `json:"impact"`
}

// TLSLibraryCoverageRow mirrors internal/api's tlsLibraryCoverageRow.
type TLSLibraryCoverageRow struct {
	Host     string `json:"host"`
	Source   string `json:"source"`
	CertID   string `json:"cert_id,omitempty"`
	CertName string `json:"cert_name,omitempty"`
}

// TLSLibraryCoverage mirrors internal/api's tlsLibraryCoverageResponse.
type TLSLibraryCoverage struct {
	Enabled   bool                    `json:"enabled"`
	Hosts     []TLSLibraryCoverageRow `json:"hosts"`
	Uncovered []string                `json:"uncovered"`
}

func tlsLibraryCertPath(id string) string { return tlsLibraryPath + "/" + url.PathEscape(id) }

// ListTLSLibrary calls GET /api/v1/tls/library.
func (c *Client) ListTLSLibrary(ctx context.Context) (TLSLibraryList, error) {
	// ref: 831c3239f22a
	return getJSON[TLSLibraryList](ctx, c, tlsLibraryPath)
}

// GetTLSLibraryCert calls GET /api/v1/tls/library/{id}.
func (c *Client) GetTLSLibraryCert(ctx context.Context, id string) (TLSLibraryCert, error) {
	return getJSON[TLSLibraryCert](ctx, c, tlsLibraryCertPath(id))
}

// TLSLibraryCoverage calls GET /api/v1/tls/library/coverage.
func (c *Client) TLSLibraryCoverage(ctx context.Context) (TLSLibraryCoverage, error) {
	return getJSON[TLSLibraryCoverage](ctx, c, tlsLibraryPath+"/coverage")
}

// ValidateTLSLibraryCert calls POST /api/v1/tls/library/validate. Nothing is stored.
func (c *Client) ValidateTLSLibraryCert(ctx context.Context, req TLSLibraryUpload) (TLSLibraryValidation, error) {
	var out TLSLibraryValidation
	err := c.do(ctx, http.MethodPost, tlsLibraryPath+"/validate", req, &out)
	return out, err
}

// AddTLSLibraryCert calls POST /api/v1/tls/library.
func (c *Client) AddTLSLibraryCert(ctx context.Context, req TLSLibraryUpload) (TLSLibraryCert, error) {
	var out TLSLibraryCert
	err := c.do(ctx, http.MethodPost, tlsLibraryPath, req, &out)
	return out, err
}

// ReplaceTLSLibraryCert calls PUT /api/v1/tls/library/{id}.
func (c *Client) ReplaceTLSLibraryCert(ctx context.Context, id string, req TLSLibraryUpload) (TLSLibraryCert, error) {
	var out TLSLibraryCert
	err := c.do(ctx, http.MethodPut, tlsLibraryCertPath(id), req, &out)
	return out, err
}

// ListTLSLibraryVersions calls GET /api/v1/tls/library/{id}/versions.
func (c *Client) ListTLSLibraryVersions(ctx context.Context, id string) (TLSLibraryVersions, error) {
	return getJSON[TLSLibraryVersions](ctx, c, tlsLibraryCertPath(id)+"/versions")
}

// RollbackTLSLibraryCert calls POST /api/v1/tls/library/{id}/rollback.
func (c *Client) RollbackTLSLibraryCert(ctx context.Context, id string, version int) (TLSLibraryCert, error) {
	return c.RollbackTLSLibrary(ctx, id, TLSLibraryRollback{Version: version})
}

// RollbackTLSLibrary is RollbackTLSLibraryCert with the swap options.
func (c *Client) RollbackTLSLibrary(ctx context.Context, id string, req TLSLibraryRollback) (TLSLibraryCert, error) {
	var out TLSLibraryCert
	err := c.do(ctx, http.MethodPost, tlsLibraryCertPath(id)+"/rollback", req, &out)
	return out, err
}

// PreviewTLSLibraryRollback reports what a rollback would change. Nothing changes.
func (c *Client) PreviewTLSLibraryRollback(ctx context.Context, id string, version int) (TLSLibraryValidation, error) {
	var out TLSLibraryValidation
	err := c.do(ctx, http.MethodPost, tlsLibraryCertPath(id)+"/rollback", TLSLibraryRollback{Version: version, DryRun: true}, &out)
	return out, err
}

// DeleteTLSLibraryCert calls DELETE /api/v1/tls/library/{id}.
func (c *Client) DeleteTLSLibraryCert(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, tlsLibraryCertPath(id), nil, nil)
}
