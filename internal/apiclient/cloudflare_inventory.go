package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// CloudflareInventoryItem mirrors one cached Cloudflare object.
type CloudflareInventoryItem struct {
	Kind         string          `json:"kind"`
	CFID         string          `json:"cf_id"`
	ZoneID       string          `json:"zone_id"`
	Name         string          `json:"name"`
	ManagedBy    string          `json:"managed_by"`
	LastSyncedAt time.Time       `json:"last_synced_at"`
	DriftState   string          `json:"drift_state"`
	Data         json.RawMessage `json:"data"`
}

// CloudflareInventoryPage is GET /api/v1/cloudflare/inventory.
type CloudflareInventoryPage struct {
	Items []CloudflareInventoryItem `json:"items"`
	Total int                       `json:"total"`
}

// CloudflareInventoryFilter narrows the inventory list.
type CloudflareInventoryFilter struct{ Kind, Zone, ManagedBy, Drift, Q string }

// CloudflareSyncStarted answers POST /api/v1/cloudflare/sync.
type CloudflareSyncStarted struct {
	RunID string   `json:"run_id"`
	Kinds []string `json:"kinds"`
}

// CloudflareDriftItem is a drifted object with its field diff.
type CloudflareDriftItem struct {
	CloudflareInventoryItem
	Diff []CloudflareFieldChange `json:"diff"`
}

// CloudflareDriftResult answers a drift resolution that was not a revert.
type CloudflareDriftResult struct {
	Action  string `json:"action"`
	Kind    string `json:"kind"`
	CFID    string `json:"cf_id"`
	DryRun  bool   `json:"dry_run"`
	Applied bool   `json:"applied"`
}

// StartCloudflareSync calls POST /api/v1/cloudflare/sync; no kinds means all.
func (c *Client) StartCloudflareSync(ctx context.Context, kinds []string) (CloudflareSyncStarted, error) {
	// ref: a927535779f1
	var out CloudflareSyncStarted
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/sync", map[string]any{"kinds": kinds}, &out)
	return out, err
}

// ListCloudflareInventory calls GET /api/v1/cloudflare/inventory.
func (c *Client) ListCloudflareInventory(ctx context.Context, f CloudflareInventoryFilter) (CloudflareInventoryPage, error) {
	q := url.Values{}
	for k, v := range map[string]string{"kind": f.Kind, "zone": f.Zone, "managed_by": f.ManagedBy, "drift": f.Drift, "q": f.Q} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return getJSON[CloudflareInventoryPage](ctx, c, "/api/v1/cloudflare/inventory?"+q.Encode())
}

// ListCloudflareDrift calls GET /api/v1/cloudflare/drift.
func (c *Client) ListCloudflareDrift(ctx context.Context) ([]CloudflareDriftItem, error) {
	out, err := getJSON[struct {
		Items []CloudflareDriftItem `json:"items"`
	}](ctx, c, "/api/v1/cloudflare/drift")
	return out.Items, err
}

// ResolveCloudflareDrift calls POST /api/v1/cloudflare/drift/{kind}/{cf_id}.
func (c *Client) ResolveCloudflareDrift(ctx context.Context, kind, id, action string, dryRun bool) (json.RawMessage, error) {
	var out json.RawMessage
	err := c.do(ctx, http.MethodPost, "/api/v1/cloudflare/drift/"+url.PathEscape(kind)+"/"+url.PathEscape(id), map[string]any{"action": action, "dry_run": dryRun}, &out)
	return out, err
}
