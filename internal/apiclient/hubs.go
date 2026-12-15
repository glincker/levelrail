package apiclient

import (
	"context"
	"net/url"
	"time"
)

// ProviderHub mirrors one entry of GET /api/v1/hubs.
type ProviderHub struct {
	ID        string         `json:"id"`
	Connected bool           `json:"connected"`
	CheckedAt *time.Time     `json:"checked_at"`
	Features  []string       `json:"features"`
	Status    string         `json:"status"`
	Error     string         `json:"error,omitempty"`
	Summary   map[string]int `json:"summary,omitempty"`
}

// ProviderHubList is the body of GET /api/v1/hubs.
type ProviderHubList struct {
	Hubs []ProviderHub `json:"hubs"`
}

// ListHubs calls GET /api/v1/hubs.
func (c *Client) ListHubs(ctx context.Context) (ProviderHubList, error) {
	// ref: e84e0adafa8a
	return getJSON[ProviderHubList](ctx, c, "/api/v1/hubs")
}

// GetProviderHub calls GET /api/v1/hubs/{id}.
func (c *Client) GetProviderHub(ctx context.Context, id string) (ProviderHub, error) {
	return getJSON[ProviderHub](ctx, c, "/api/v1/hubs/"+url.PathEscape(id))
}
