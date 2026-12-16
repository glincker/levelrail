package apiclient

import (
	"context"
	"net/http"
)

// AutoPromoteSoak is how far the current release is through its soak.
type AutoPromoteSoak struct {
	RequiredSeconds  int64 `json:"required_seconds"`
	HealthySeconds   int64 `json:"healthy_seconds"`
	RemainingSeconds int64 `json:"remaining_seconds"`
	Healthy          bool  `json:"healthy"`
}

// AutoPromoteLast is the last automatic promotion.
type AutoPromoteLast struct {
	At             string `json:"at"`
	TargetApp      string `json:"target_app"`
	Result         string `json:"result"`
	Detail         string `json:"detail,omitempty"`
	ApprovalID     string `json:"approval_id,omitempty"`
	ApprovalStatus string `json:"approval_status,omitempty"`
}

// AutoPromoteResource is GET and PUT /api/v1/apps/{name}/auto-promote.
type AutoPromoteResource struct {
	App             string           `json:"app"`
	Enabled         bool             `json:"enabled"`
	TargetApp       string           `json:"target_app,omitempty"`
	Environment     string           `json:"environment,omitempty"`
	NeedsApproval   bool             `json:"needs_approval"`
	RequiredSeconds int64            `json:"required_seconds"`
	Soak            *AutoPromoteSoak `json:"soak,omitempty"`
	Waiting         string           `json:"waiting,omitempty"`
	Detail          string           `json:"detail,omitempty"`
	Last            *AutoPromoteLast `json:"last,omitempty"`
}

// GetAutoPromote calls GET /api/v1/apps/{name}/auto-promote.
func (c *Client) GetAutoPromote(ctx context.Context, name string) (AutoPromoteResource, error) {
	// ref: 9565bee06f31
	return getJSON[AutoPromoteResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/auto-promote")
}

// SetAutoPromote calls PUT /api/v1/apps/{name}/auto-promote; target may be empty.
func (c *Client) SetAutoPromote(ctx context.Context, name string, enabled bool, target string) (AutoPromoteResource, error) {
	var out AutoPromoteResource
	body := map[string]any{"enabled": enabled}
	if target != "" {
		body["target"] = target
	}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/auto-promote", body, &out)
	return out, err
}
