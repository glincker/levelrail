package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareZoneSecurity is GET /api/v1/cloudflare/zones/{zone_id}/security.
type CloudflareZoneSecurity struct {
	SSL         string `json:"ssl"`
	AlwaysHTTPS bool   `json:"always_https"`
	MinTLS      string `json:"min_tls"`
	HSTS        struct {
		Enabled           bool `json:"enabled"`
		MaxAge            int  `json:"max_age"`
		IncludeSubdomains bool `json:"include_subdomains"`
		Preload           bool `json:"preload"`
	} `json:"hsts"`
	Sources map[string]string `json:"sources"`
}

func cloudflareZoneSecurityPath(zoneID string) string {
	// ref: 1b096fce30e7
	return "/api/v1/cloudflare/zones/" + url.PathEscape(zoneID) + "/security"
}

// GetCloudflareZoneSecurity calls GET /api/v1/cloudflare/zones/{zone_id}/security.
func (c *Client) GetCloudflareZoneSecurity(ctx context.Context, zoneID string) (CloudflareZoneSecurity, error) {
	return getJSON[CloudflareZoneSecurity](ctx, c, cloudflareZoneSecurityPath(zoneID))
}

// SetCloudflareZoneSecurity calls PUT /api/v1/cloudflare/zones/{zone_id}/security with a partial patch;
// a dry run answers the diff as a generic map.
func (c *Client) SetCloudflareZoneSecurity(ctx context.Context, zoneID string, patch map[string]any, dryRun bool) (map[string]any, error) {
	body := make(map[string]any, len(patch)+1)
	for k, v := range patch {
		body[k] = v
	}
	body["dry_run"] = dryRun
	var out map[string]any
	err := c.do(ctx, http.MethodPut, cloudflareZoneSecurityPath(zoneID), body, &out)
	return out, err
}
