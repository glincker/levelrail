package apiclient

import (
	"context"
	"net/url"
	"time"
)

// ReusableConnection is one saved connection whose key can be reused.
type ReusableConnection struct {
	Ref            string     `json:"ref"`
	Kind           string     `json:"kind"`
	Provider       string     `json:"provider"`
	Label          string     `json:"label"`
	Scope          string     `json:"scope"`
	ScopeID        string     `json:"scope_id,omitempty"`
	OwnerLabel     string     `json:"owner_label"`
	LastVerified   *time.Time `json:"last_verified,omitempty"`
	Health         string     `json:"health"`
	Capabilities   []string   `json:"capabilities"`
	BoundCount     int        `json:"bound_count"`
	FullAccountKey bool       `json:"full_account_key"`
	NeedsDerive    bool       `json:"needs_derive"`
	Warnings       []string   `json:"warnings"`
	Preselected    bool       `json:"preselected"`
}

// CompatibleConnections is the GET /api/v1/connections/compatible body.
type CompatibleConnections struct {
	Mode       string               `json:"mode"`
	Candidates []ReusableConnection `json:"candidates"`
	DeepLink   string               `json:"deep_link,omitempty"`
}

// CompatibleConnections calls GET /api/v1/connections/compatible.
func (c *Client) CompatibleConnections(ctx context.Context, consumer, provider string) (CompatibleConnections, error) {
	// ref: 49dd7dfa05a4
	q := url.Values{"consumer": {consumer}, "provider": {provider}}
	return getJSON[CompatibleConnections](ctx, c, "/api/v1/connections/compatible?"+q.Encode())
}
