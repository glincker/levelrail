package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// HetznerHubCheck is the last inspection of the token.
type HetznerHubCheck struct {
	Status    string    `json:"status"`
	Valid     bool      `json:"valid"`
	Readable  []string  `json:"readable_kinds"`
	Missing   []string  `json:"missing_kinds"`
	CheckedAt time.Time `json:"checked_at"`
}

// HetznerHub mirrors GET /api/v1/hetzner. It never carries the token.
type HetznerHub struct {
	Connected bool             `json:"connected"`
	Check     *HetznerHubCheck `json:"check,omitempty"`
	CheckedAt time.Time        `json:"checked_at,omitzero"`
	Help      struct {
		TokenURL string `json:"token_url"`
		Scope    string `json:"scope"`
	} `json:"help"`
}

// HetznerItem is one inventory row.
type HetznerItem struct {
	Provider  string            `json:"provider"`
	Kind      string            `json:"kind"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Location  string            `json:"location"`
	Labels    map[string]string `json:"labels"`
	CreatedAt string            `json:"created_at"`
	Attrs     map[string]string `json:"attrs"`
}

// HetznerInventoryPage mirrors GET /api/v1/hetzner/inventory.
type HetznerInventoryPage struct {
	Kind   string        `json:"kind"`
	Items  []HetznerItem `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
	Meta   struct {
		Cached     bool   `json:"cached"`
		Stale      bool   `json:"stale"`
		AgeSeconds int    `json:"age_seconds"`
		CheckedAt  string `json:"checked_at"`
	} `json:"meta"`
}

// GetHetznerHub calls GET /api/v1/hetzner.
func (c *Client) GetHetznerHub(ctx context.Context) (HetznerHub, error) {
	// ref: 1fc8232c3a77
	return getJSON[HetznerHub](ctx, c, "/api/v1/hetzner")
}

// ConnectHetznerHub calls PUT /api/v1/hetzner.
func (c *Client) ConnectHetznerHub(ctx context.Context, token string, allowNarrower bool) (HetznerHub, error) {
	var out HetznerHub
	err := c.do(ctx, http.MethodPut, "/api/v1/hetzner", map[string]any{"token": token, "allow_narrower": allowNarrower}, &out)
	return out, err
}

// RecheckHetznerHub calls POST /api/v1/hetzner/recheck.
func (c *Client) RecheckHetznerHub(ctx context.Context) (HetznerHub, error) {
	var out HetznerHub
	err := c.do(ctx, http.MethodPost, "/api/v1/hetzner/recheck", nil, &out)
	return out, err
}

// DisconnectHetznerHub calls DELETE /api/v1/hetzner.
func (c *Client) DisconnectHetznerHub(ctx context.Context) error {
	return c.del(ctx, "/api/v1/hetzner")
}

// ListHetznerInventory calls GET /api/v1/hetzner/inventory.
func (c *Client) ListHetznerInventory(ctx context.Context, kind string, limit, offset int) (HetznerInventoryPage, error) {
	q := url.Values{"kind": {kind}}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	return getJSON[HetznerInventoryPage](ctx, c, "/api/v1/hetzner/inventory?"+q.Encode())
}
