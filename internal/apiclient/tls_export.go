package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"

	"github.com/glincker/levelrail/kit/httpx"
)

// TLSExportSource mirrors internal/api's tlsExportSource.
type TLSExportSource struct {
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Version int    `json:"version,omitempty"`
	App     string `json:"app,omitempty"`
	Host    string `json:"host,omitempty"`
}

// TLSExportRequest mirrors internal/api's tlsExportRequest.
type TLSExportRequest struct {
	Source            TLSExportSource `json:"source"`
	Format            string          `json:"format"`
	IncludeKey        bool            `json:"include_key,omitempty"`
	ConfirmPrivateKey bool            `json:"confirm_private_key,omitempty"`
	Name              string          `json:"name,omitempty"`
	Namespace         string          `json:"namespace,omitempty"`
	Password          string          `json:"password,omitempty"`
	Legacy            bool            `json:"legacy,omitempty"`
}

// ExportTLSCertificate calls POST /api/v1/tls/export and returns the file bytes and the server's suggested name.
func (c *Client) ExportTLSCertificate(ctx context.Context, req TLSExportRequest) ([]byte, string, error) {
	// ref: 66fb58e2b487
	payload, err := json.Marshal(req) //nolint:gosec // the export password is the request itself, sent only to the API
	if err != nil {
		return nil, "", fmt.Errorf("encode request body: %w", err)
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/tls/export", bytes.NewReader(payload)) //nolint:gosec // c.baseURL is the operator-supplied API target
	if err != nil {
		return nil, "", fmt.Errorf("build request: %w", err)
	}
	hr.Header.Set(headerContentType, contentTypeJSON)
	if c.token != "" {
		hr.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.session != nil {
		hr.AddCookie(c.session)
	}
	if c.userAgent != "" {
		hr.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := c.hc.Do(hr) //nolint:gosec // same target as above
	if err != nil {
		return nil, "", fmt.Errorf("request POST %s: %w", c.baseURL+"/api/v1/tls/export", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := httpx.ReadAll(resp.Body, httpx.MaxDownload)
	if err != nil {
		return nil, "", fmt.Errorf("read response body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", &APIError{StatusCode: resp.StatusCode, Message: ExtractErrorMessage(data), RetryAfter: retryAfterHeader(resp.Header), Firewall: FirewallBlockOf(resp, data)}
	}
	_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	return data, params["filename"], nil
}
