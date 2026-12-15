package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareZoneSettings are the zone settings the console shows.
type CloudflareZoneSettings struct {
	SSL             string `json:"ssl"`
	AlwaysUseHTTPS  string `json:"always_use_https"`
	MinTLSVersion   string `json:"min_tls_version"`
	DevelopmentMode string `json:"development_mode"`
	CacheLevel      string `json:"cache_level"`
}

// CloudflareZone mirrors one zone of GET /api/v1/cloudflare/zones.
type CloudflareZone struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Status      string                 `json:"status"`
	Plan        string                 `json:"plan"`
	NameServers []string               `json:"nameservers"`
	Settings    CloudflareZoneSettings `json:"settings"`
}

// CloudflareFieldChange is one field of a change plan.
type CloudflareFieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// CloudflarePlan is the change plan every console write returns.
type CloudflarePlan struct {
	Resource string                  `json:"resource"`
	ID       string                  `json:"id"`
	Action   string                  `json:"action"`
	Before   map[string]any          `json:"before"`
	After    map[string]any          `json:"after"`
	Diff     []CloudflareFieldChange `json:"diff"`
	Critical bool                    `json:"critical"`
	Reason   string                  `json:"reason,omitempty"`
}

// CloudflareOutcome is a write answer: the plan, whether it ran, and the result.
type CloudflareOutcome struct {
	Plan    CloudflarePlan `json:"plan"`
	DryRun  bool           `json:"dry_run"`
	Applied bool           `json:"applied"`
	Result  any            `json:"result,omitempty"`
}

// CloudflareZoneSettingsPatch holds the wanted values; nil leaves a setting alone.
type CloudflareZoneSettingsPatch struct {
	SSL             *string `json:"ssl,omitempty"`
	AlwaysUseHTTPS  *string `json:"always_use_https,omitempty"`
	MinTLSVersion   *string `json:"min_tls_version,omitempty"`
	DevelopmentMode *string `json:"development_mode,omitempty"`
	CacheLevel      *string `json:"cache_level,omitempty"`
	DryRun          bool    `json:"dry_run,omitempty"`
}

// ListCloudflareZones calls GET /api/v1/cloudflare/zones.
func (c *Client) ListCloudflareZones(ctx context.Context) ([]CloudflareZone, error) {
	// ref: 635b4250e4c1
	out, err := getJSON[struct {
		Zones []CloudflareZone `json:"zones"`
	}](ctx, c, "/api/v1/cloudflare/zones")
	return out.Zones, err
}

// GetCloudflareZone calls GET /api/v1/cloudflare/zones/{zone}; zone is an id or a name.
func (c *Client) GetCloudflareZone(ctx context.Context, zone string) (CloudflareZone, error) {
	return getJSON[CloudflareZone](ctx, c, "/api/v1/cloudflare/zones/"+url.PathEscape(zone))
}

// PatchCloudflareZoneSettings calls PATCH /api/v1/cloudflare/zones/{zone}/settings.
func (c *Client) PatchCloudflareZoneSettings(ctx context.Context, zone string, p CloudflareZoneSettingsPatch) (CloudflareOutcome, error) {
	var out CloudflareOutcome
	err := c.do(ctx, http.MethodPatch, "/api/v1/cloudflare/zones/"+url.PathEscape(zone)+"/settings", p, &out)
	return out, err
}
