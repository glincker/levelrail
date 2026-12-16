package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// DigitalOceanHubCheck is the last inspection of the token.
type DigitalOceanHubCheck struct {
	Status      string         `json:"status"`
	Valid       bool           `json:"valid"`
	Readable    []string       `json:"readable_kinds"`
	Missing     []string       `json:"missing_kinds"`
	NotReadable []string       `json:"not_readable_kinds"`
	Counts      map[string]int `json:"counts"`
	CheckedAt   time.Time      `json:"checked_at"`
}

// DigitalOceanHub mirrors GET /api/v1/digitalocean. It never carries the token.
type DigitalOceanHub struct {
	Connected bool                  `json:"connected"`
	Check     *DigitalOceanHubCheck `json:"check,omitempty"`
	CheckedAt time.Time             `json:"checked_at,omitzero"`
	Help      struct {
		TokenURL string `json:"token_url"`
		Scope    string `json:"scope"`
	} `json:"help"`
}

// DigitalOceanItem is one inventory row.
type DigitalOceanItem struct {
	Provider  string            `json:"provider"`
	Kind      string            `json:"kind"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	Region    string            `json:"region"`
	Size      string            `json:"size"`
	IPs       []string          `json:"ips"`
	Tags      []string          `json:"tags"`
	CreatedAt string            `json:"created_at"`
	Attrs     map[string]string `json:"attrs"`
}

// DigitalOceanInventoryPage mirrors GET /api/v1/digitalocean/inventory.
type DigitalOceanInventoryPage struct {
	Kind   string             `json:"kind"`
	Domain string             `json:"domain,omitempty"`
	Items  []DigitalOceanItem `json:"items"`
	Total  int                `json:"total"`
	Limit  int                `json:"limit"`
	Offset int                `json:"offset"`
}

// GetDigitalOceanHub calls GET /api/v1/digitalocean.
func (c *Client) GetDigitalOceanHub(ctx context.Context) (DigitalOceanHub, error) {
	// ref: 75c9516e2e4d
	return getJSON[DigitalOceanHub](ctx, c, "/api/v1/digitalocean")
}

// ConnectDigitalOceanHub calls PUT /api/v1/digitalocean.
func (c *Client) ConnectDigitalOceanHub(ctx context.Context, token string, allowNarrower bool) (DigitalOceanHub, error) {
	var out DigitalOceanHub
	err := c.do(ctx, http.MethodPut, "/api/v1/digitalocean", map[string]any{"token": token, "allow_narrower": allowNarrower}, &out)
	return out, err
}

// RecheckDigitalOceanHub calls POST /api/v1/digitalocean/recheck.
func (c *Client) RecheckDigitalOceanHub(ctx context.Context) (DigitalOceanHub, error) {
	var out DigitalOceanHub
	err := c.do(ctx, http.MethodPost, "/api/v1/digitalocean/recheck", nil, &out)
	return out, err
}

// DisconnectDigitalOceanHub calls DELETE /api/v1/digitalocean.
func (c *Client) DisconnectDigitalOceanHub(ctx context.Context) error {
	return c.del(ctx, "/api/v1/digitalocean")
}

// ListDigitalOceanInventory calls GET /api/v1/digitalocean/inventory.
func (c *Client) ListDigitalOceanInventory(ctx context.Context, kind, domain string, limit, offset int) (DigitalOceanInventoryPage, error) {
	q := url.Values{"kind": {kind}}
	if domain != "" {
		q.Set("domain", domain)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	return getJSON[DigitalOceanInventoryPage](ctx, c, "/api/v1/digitalocean/inventory?"+q.Encode())
}
