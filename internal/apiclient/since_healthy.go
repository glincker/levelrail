package apiclient

import (
	"context"
	"time"
)

// SinceHealthyEntry is one recorded change; it carries names only.
type SinceHealthyEntry struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	Title string    `json:"title"`
	Actor string    `json:"actor,omitempty"`
	Keys  []string  `json:"keys,omitempty"`
	Ref   string    `json:"ref,omitempty"`
	Count int       `json:"count,omitempty"`
}

// SinceHealthyNote says why a source is incomplete.
type SinceHealthyNote struct {
	Source string `json:"source"`
	State  string `json:"state"`
}

// SinceHealthy is what changed since the app last worked, oldest first.
type SinceHealthy struct {
	App     string              `json:"app"`
	Since   time.Time           `json:"since,omitzero"`
	Until   time.Time           `json:"until"`
	Basis   string              `json:"basis"`
	Entries []SinceHealthyEntry `json:"entries"`
	Notes   []SinceHealthyNote  `json:"notes,omitempty"`
}

// GetAppSinceHealthy calls GET /api/v1/apps/{name}/since-healthy.
func (c *Client) GetAppSinceHealthy(ctx context.Context, app string) (SinceHealthy, error) {
	// ref: 837dfc692585
	return getJSON[SinceHealthy](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/since-healthy")
}
