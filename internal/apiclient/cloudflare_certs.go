package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareEdgeCert is one edge certificate pack of a zone.
type CloudflareEdgeCert struct {
	ID        string   `json:"id"`
	Type      string   `json:"type"`
	Hosts     []string `json:"hosts"`
	Status    string   `json:"status"`
	Authority string   `json:"authority"`
	ExpiresAt string   `json:"expires_at"`
}

// CloudflareCertInstall names where an origin certificate is installed.
type CloudflareCertInstall struct {
	App    string `json:"app"`
	Domain string `json:"domain"`
}

// CloudflareOriginCert is one origin certificate of a zone; it never carries a key.
type CloudflareOriginCert struct {
	ID               string                  `json:"id"`
	Hosts            []string                `json:"hosts"`
	KeyType          string                  `json:"key_type"`
	ExpiresAt        string                  `json:"expires_at"`
	Installed        []CloudflareCertInstall `json:"installed"`
	LevelrailManaged bool                    `json:"levelrail_managed"`
}

// CloudflareCertZone groups a zone's SSL mode and certificates.
type CloudflareCertZone struct {
	ZoneID  string                 `json:"zone_id"`
	Zone    string                 `json:"zone"`
	SSLMode string                 `json:"ssl_mode"`
	Edge    []CloudflareEdgeCert   `json:"edge"`
	Origin  []CloudflareOriginCert `json:"origin"`
}

// CloudflareCertList is GET /api/v1/cloudflare/certificates.
type CloudflareCertList struct {
	Zones   []CloudflareCertZone `json:"zones"`
	Sources map[string]string    `json:"sources"`
}

// CloudflareIssueOriginRequest is the body of POST /api/v1/cloudflare/certificates/origin.
type CloudflareIssueOriginRequest struct {
	ZoneID       string                 `json:"zone_id"`
	Hosts        []string               `json:"hosts"`
	KeyType      string                 `json:"key_type,omitempty"`
	ValidityDays int                    `json:"validity_days,omitempty"`
	Install      *CloudflareCertInstall `json:"install,omitempty"`
	DryRun       bool                   `json:"dry_run,omitempty"`
}

// ListCloudflareCertificates calls GET /api/v1/cloudflare/certificates, for one zone id when given.
func (c *Client) ListCloudflareCertificates(ctx context.Context, zone string) (CloudflareCertList, error) {
	// ref: 9fd041f26400
	p := "/api/v1/cloudflare/certificates"
	if zone != "" {
		p += "?zone=" + url.QueryEscape(zone)
	}
	return getJSON[CloudflareCertList](ctx, c, p)
}

// IssueCloudflareOriginCert calls POST /api/v1/cloudflare/certificates/origin; a dry run returns the plan.
func (c *Client) IssueCloudflareOriginCert(ctx context.Context, req CloudflareIssueOriginRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/certificates/origin", req, &out)
	return out, err
}

// RevokeCloudflareOriginCert calls DELETE /api/v1/cloudflare/certificates/origin/{id}.
func (c *Client) RevokeCloudflareOriginCert(ctx context.Context, id string, force, dryRun bool) (map[string]any, error) {
	v := url.Values{}
	if force {
		v.Set("force", "true")
	}
	if dryRun {
		v.Set("dry_run", "true")
	}
	p := "/api/v1/cloudflare/certificates/origin/" + url.PathEscape(id)
	if len(v) > 0 {
		p += "?" + v.Encode()
	}
	var out map[string]any
	err := c.do(ctx, http.MethodDelete, p, nil, &out)
	return out, err
}

// SetCloudflareSSLMode calls PUT /api/v1/cloudflare/zones/{zone_id}/ssl-mode.
func (c *Client) SetCloudflareSSLMode(ctx context.Context, zoneID, mode string, force, dryRun bool) (map[string]any, error) {
	var out map[string]any
	body := map[string]any{"mode": mode, "force": force, "dry_run": dryRun}
	err := c.do(ctx, http.MethodPut, "/api/v1/cloudflare/zones/"+url.PathEscape(zoneID)+"/ssl-mode", body, &out)
	return out, err
}
