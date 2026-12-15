package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareDNSRecord mirrors one record of GET /api/v1/cloudflare/zones/{zone}/dns.
type CloudflareDNSRecord struct {
	ID         string  `json:"id,omitempty"`
	Type       string  `json:"type"`
	Name       string  `json:"name"`
	Content    string  `json:"content"`
	TTL        int     `json:"ttl"`
	Proxied    bool    `json:"proxied"`
	Priority   *int    `json:"priority,omitempty"`
	Comment    string  `json:"comment,omitempty"`
	ManagedBy  *string `json:"managed_by,omitempty"`
	ModifiedAt string  `json:"modified_at,omitempty"`
}

// CloudflareDNSPatch holds the wanted values; nil leaves a field alone.
type CloudflareDNSPatch struct {
	Type     *string `json:"type,omitempty"`
	Name     *string `json:"name,omitempty"`
	Content  *string `json:"content,omitempty"`
	TTL      *int    `json:"ttl,omitempty"`
	Proxied  *bool   `json:"proxied,omitempty"`
	Priority *int    `json:"priority,omitempty"`
	Comment  *string `json:"comment,omitempty"`
}

// CloudflareDNSChange is one record an import rewrites.
type CloudflareDNSChange struct {
	Before CloudflareDNSRecord `json:"before"`
	After  CloudflareDNSRecord `json:"after"`
}

// CloudflareDNSPlan is what an import does or would do.
type CloudflareDNSPlan struct {
	Create []CloudflareDNSRecord `json:"create"`
	Update []CloudflareDNSChange `json:"update"`
	Delete []CloudflareDNSRecord `json:"delete"`
}

// CloudflareDNSImportRequest is the body of POST .../dns/import.
type CloudflareDNSImportRequest struct {
	Format  string `json:"format"`
	Content string `json:"content"`
	Mode    string `json:"mode,omitempty"`
	DryRun  bool   `json:"dry_run,omitempty"`
}

// CloudflareDNSRecordError names a record that failed.
type CloudflareDNSRecordError struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Error string `json:"error"`
}

// CloudflareDNSImportResult is the answer of an import.
type CloudflareDNSImportResult struct {
	Plan    CloudflareDNSPlan          `json:"plan"`
	Applied bool                       `json:"applied"`
	Errors  []CloudflareDNSRecordError `json:"errors"`
}

func cloudflareDNSPath(zone, tail string) string {
	// ref: 31c6af99bfdf
	return "/api/v1/cloudflare/zones/" + url.PathEscape(zone) + "/dns" + tail
}

func cloudflareDNSForce(force bool) string {
	if force {
		return "?force=true"
	}
	return ""
}

// ListCloudflareDNS calls GET /api/v1/cloudflare/zones/{zone}/dns.
func (c *Client) ListCloudflareDNS(ctx context.Context, zone string) ([]CloudflareDNSRecord, error) {
	out, err := getJSON[struct {
		Items []CloudflareDNSRecord `json:"items"`
	}](ctx, c, cloudflareDNSPath(zone, ""))
	return out.Items, err
}

// CreateCloudflareDNS calls POST /api/v1/cloudflare/zones/{zone}/dns.
func (c *Client) CreateCloudflareDNS(ctx context.Context, zone string, rec CloudflareDNSRecord) (CloudflareDNSRecord, error) {
	var out CloudflareDNSRecord
	err := c.do(ctx, http.MethodPost, cloudflareDNSPath(zone, ""), rec, &out)
	return out, err
}

// PatchCloudflareDNS calls PATCH /api/v1/cloudflare/zones/{zone}/dns/{id}; force edits a record Levelrail did not create.
func (c *Client) PatchCloudflareDNS(ctx context.Context, zone, id string, p CloudflareDNSPatch, force bool) (CloudflareDNSRecord, error) {
	var out CloudflareDNSRecord
	err := c.do(ctx, http.MethodPatch, cloudflareDNSPath(zone, "/"+url.PathEscape(id))+cloudflareDNSForce(force), p, &out)
	return out, err
}

// DeleteCloudflareDNS calls DELETE /api/v1/cloudflare/zones/{zone}/dns/{id}.
func (c *Client) DeleteCloudflareDNS(ctx context.Context, zone, id string, force bool) error {
	return c.do(ctx, http.MethodDelete, cloudflareDNSPath(zone, "/"+url.PathEscape(id))+cloudflareDNSForce(force), nil, nil)
}

// ExportCloudflareDNS calls GET /api/v1/cloudflare/zones/{zone}/dns/export and returns the file text.
func (c *Client) ExportCloudflareDNS(ctx context.Context, zone, format string) (string, error) {
	raw, err := c.rawRequest(ctx, http.MethodGet, cloudflareDNSPath(zone, "/export")+"?format="+url.QueryEscape(format), nil)
	return string(raw), err
}

// ImportCloudflareDNS calls POST /api/v1/cloudflare/zones/{zone}/dns/import.
func (c *Client) ImportCloudflareDNS(ctx context.Context, zone string, req CloudflareDNSImportRequest) (CloudflareDNSImportResult, error) {
	var out CloudflareDNSImportResult
	err := c.do(ctx, http.MethodPost, cloudflareDNSPath(zone, "/import"), req, &out)
	return out, err
}
