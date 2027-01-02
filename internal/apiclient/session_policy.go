package apiclient

import (
	"context"
	"net/http"
)

// SessionPolicy mirrors internal/api's sessionPolicyResource.
type SessionPolicy struct {
	TeamID      string   `json:"team_id"`
	TeamName    string   `json:"team_name"`
	IdleTimeout string   `json:"idle_timeout"`
	MaxLifetime string   `json:"max_lifetime"`
	IPAllowlist []string `json:"ip_allowlist"`
	RequireMFA  bool     `json:"require_mfa"`
	MaxSessions int      `json:"max_concurrent_sessions"`
	OnLimit     string   `json:"on_limit"`
	UpdatedBy   string   `json:"updated_by"`
	UpdatedAt   string   `json:"updated_at"`
}

// SessionPolicyRequest is the body of a policy save; durations use Go syntax such as 30m or 12h.
type SessionPolicyRequest struct {
	IdleTimeout string   `json:"idle_timeout"`
	MaxLifetime string   `json:"max_lifetime"`
	IPAllowlist []string `json:"ip_allowlist"`
	RequireMFA  bool     `json:"require_mfa"`
	MaxSessions int      `json:"max_concurrent_sessions"`
	OnLimit     string   `json:"on_limit"`
}

// EffectiveSessionPolicy is the merged policy that applies to the caller.
type EffectiveSessionPolicy struct {
	IdleTimeout string `json:"idle_timeout"`
	MaxLifetime string `json:"max_lifetime"`
	RequireMFA  bool   `json:"require_mfa"`
	MaxSessions int    `json:"max_concurrent_sessions"`
	OnLimit     string `json:"on_limit"`
	AllowLists  int    `json:"allowlists"`
	YourAddress string `json:"your_address"`
	Allowed     bool   `json:"address_allowed"`
	Remembered  bool   `json:"remembered"`
}

// InstanceSessionPolicy is the instance wide session limits, which team policies can only tighten.
type InstanceSessionPolicy struct {
	MaxLifetime  string            `json:"max_lifetime"`
	IdleTimeout  string            `json:"idle_timeout"`
	RememberDays int               `json:"remember_days"`
	RememberIdle string            `json:"remember_idle"`
	MaxSessions  int               `json:"max_concurrent_sessions"`
	ExpiryNotice string            `json:"expiry_notice"`
	Sources      map[string]string `json:"sources"`
	LiveSessions int               `json:"live_sessions"`
	LivePeople   int               `json:"live_people"`
}

// InstanceSessionPolicyRequest changes only the fields that are set. Confirm accepts longer limits and ended sessions.
type InstanceSessionPolicyRequest struct {
	MaxLifetime  *string `json:"max_lifetime,omitempty"`
	IdleTimeout  *string `json:"idle_timeout,omitempty"`
	RememberDays *int    `json:"remember_days,omitempty"`
	RememberIdle *string `json:"remember_idle,omitempty"`
	MaxSessions  *int    `json:"max_concurrent_sessions,omitempty"`
	ExpiryNotice *string `json:"expiry_notice,omitempty"`
	Confirm      bool    `json:"confirm,omitempty"`
}

// RevokeAllSessionsResult counts the sessions a sign-out of everyone ended.
type RevokeAllSessionsResult struct {
	Revoked         int  `json:"revoked"`
	Failed          int  `json:"failed"`
	KeptYourSession bool `json:"kept_your_session"`
}

// InstanceSessionPolicy calls GET /api/v1/security/session-policy/instance.
func (c *Client) InstanceSessionPolicy(ctx context.Context) (InstanceSessionPolicy, error) {
	return getJSON[InstanceSessionPolicy](ctx, c, "/api/v1/security/session-policy/instance")
}

// SetInstanceSessionPolicy calls PUT /api/v1/security/session-policy/instance.
func (c *Client) SetInstanceSessionPolicy(ctx context.Context, req InstanceSessionPolicyRequest) (InstanceSessionPolicy, error) {
	var out InstanceSessionPolicy
	err := c.do(ctx, http.MethodPut, "/api/v1/security/session-policy/instance", req, &out)
	return out, err
}

// RevokeAllSessions calls POST /api/v1/security/sessions/revoke-all. API tokens are not affected.
func (c *Client) RevokeAllSessions(ctx context.Context, includeCurrent bool) (RevokeAllSessionsResult, error) {
	var out RevokeAllSessionsResult
	err := c.do(ctx, http.MethodPost, "/api/v1/security/sessions/revoke-all",
		map[string]bool{"confirm": true, "include_current": includeCurrent}, &out)
	return out, err
}

// ListSessionPolicies calls GET /api/v1/security/session-policies.
func (c *Client) ListSessionPolicies(ctx context.Context) ([]SessionPolicy, error) {
	return getJSON[[]SessionPolicy](ctx, c, "/api/v1/security/session-policies")
}

// SetSessionPolicy calls PUT /api/v1/security/session-policies/{team_id}.
func (c *Client) SetSessionPolicy(ctx context.Context, teamID string, req SessionPolicyRequest) (SessionPolicy, error) {
	var out SessionPolicy
	err := c.do(ctx, http.MethodPut, "/api/v1/security/session-policies/"+PathEscape(teamID), req, &out)
	return out, err
}

// ClearSessionPolicy calls DELETE /api/v1/security/session-policies/{team_id}.
func (c *Client) ClearSessionPolicy(ctx context.Context, teamID string) error {
	return c.del(ctx, "/api/v1/security/session-policies/"+PathEscape(teamID))
}

// EffectiveSessionPolicy calls GET /api/v1/security/session-policy/effective.
func (c *Client) EffectiveSessionPolicy(ctx context.Context) (EffectiveSessionPolicy, error) {
	return getJSON[EffectiveSessionPolicy](ctx, c, "/api/v1/security/session-policy/effective")
}
