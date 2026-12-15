package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// CloudflareCacheStatus is GET /api/v1/cloudflare/zones/{zone_id}/cache.
type CloudflareCacheStatus struct {
	ZoneID          string `json:"zone_id"`
	CacheLevel      string `json:"cache_level"`
	BrowserTTL      int    `json:"browser_ttl"`
	DevelopmentMode struct {
		On        bool    `json:"on"`
		ExpiresAt *string `json:"expires_at"`
	} `json:"development_mode"`
	AlwaysOnline bool `json:"always_online"`
	TieredCache  bool `json:"tiered_cache"`
	RecentPurges []struct {
		At     string `json:"at"`
		By     string `json:"by"`
		Kind   string `json:"kind"`
		Count  int    `json:"count"`
		Source string `json:"source"`
	} `json:"recent_purges"`
}

// CloudflarePurgeRequest names exactly one purge kind.
type CloudflarePurgeRequest struct {
	URLs       []string `json:"urls,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	Hosts      []string `json:"hosts,omitempty"`
	Prefixes   []string `json:"prefixes,omitempty"`
	Everything bool     `json:"everything,omitempty"`
	DryRun     bool     `json:"dry_run"`
}

// CloudflareAnalytics is GET /api/v1/cloudflare/zones/{zone_id}/analytics.
type CloudflareAnalytics struct {
	Series []CloudflareAnalyticsPoint `json:"series"`
	Totals CloudflareAnalyticsPoint   `json:"totals"`
	Range  struct {
		Since string `json:"since"`
		Until string `json:"until"`
		Step  string `json:"step"`
	} `json:"range"`
}

// CloudflareAnalyticsPoint is one bucket; T is empty in the totals.
type CloudflareAnalyticsPoint struct {
	T              string `json:"t,omitempty"`
	Requests       int64  `json:"requests"`
	CachedRequests int64  `json:"cached_requests"`
	Bytes          int64  `json:"bytes"`
	CachedBytes    int64  `json:"cached_bytes"`
	Threats        int64  `json:"threats"`
	Status4xx      int64  `json:"status_4xx"`
	Status5xx      int64  `json:"status_5xx"`
}

func cloudflareZoneCachePath(zoneID, tail string) string {
	// ref: fbf0aeaa26c7
	return "/api/v1/cloudflare/zones/" + url.PathEscape(zoneID) + tail
}

// GetCloudflareCache calls GET /api/v1/cloudflare/zones/{zone_id}/cache.
func (c *Client) GetCloudflareCache(ctx context.Context, zoneID string) (CloudflareCacheStatus, error) {
	return getJSON[CloudflareCacheStatus](ctx, c, cloudflareZoneCachePath(zoneID, "/cache"))
}

// PurgeCloudflareCache calls POST /api/v1/cloudflare/zones/{zone_id}/cache/purge.
func (c *Client) PurgeCloudflareCache(ctx context.Context, zoneID string, req CloudflarePurgeRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, cloudflareZoneCachePath(zoneID, "/cache/purge"), req, &out)
	return out, err
}

// SetCloudflareDevMode calls PUT /api/v1/cloudflare/zones/{zone_id}/cache/development-mode.
func (c *Client) SetCloudflareDevMode(ctx context.Context, zoneID string, on, dryRun bool) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPut, cloudflareZoneCachePath(zoneID, "/cache/development-mode"), map[string]any{"on": on, "dry_run": dryRun}, &out)
	return out, err
}

// GetCloudflareAnalytics calls GET /api/v1/cloudflare/zones/{zone_id}/analytics; empty values use the server defaults.
func (c *Client) GetCloudflareAnalytics(ctx context.Context, zoneID, since, until, step string) (CloudflareAnalytics, error) {
	q := url.Values{}
	for k, v := range map[string]string{"since": since, "until": until, "step": step} {
		if v != "" {
			q.Set(k, v)
		}
	}
	p := cloudflareZoneCachePath(zoneID, "/analytics")
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	return getJSON[CloudflareAnalytics](ctx, c, p)
}
