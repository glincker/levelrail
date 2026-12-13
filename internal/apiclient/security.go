package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// PostureFix mirrors internal/api's postureFix: a dashboard link, a named
// one-click action, and an optional CLI command without the program name.
type PostureFix struct {
	Kind   string            `json:"kind"`
	Link   string            `json:"link,omitempty"`
	Action string            `json:"action,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	CLI    string            `json:"cli,omitempty"`
}

// PostureItem mirrors internal/api's postureItem.
type PostureItem struct {
	ID       string      `json:"id"`
	Severity string      `json:"severity"`
	Status   string      `json:"status"`
	Count    int         `json:"count"`
	Subjects []string    `json:"subjects,omitempty"`
	Detail   string      `json:"detail,omitempty"`
	Fix      *PostureFix `json:"fix,omitempty"`
}

// PostureCounts mirrors internal/api's postureCounts.
type PostureCounts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Unknown  int `json:"unknown"`
	Passing  int `json:"passing"`
	// Unverified counts host checks the install cannot prove either way.
	Unverified int `json:"unverified"`
}

// SecurityPosture mirrors internal/api's postureResponse. Items is empty
// unless the caller is an admin (Full).
type SecurityPosture struct {
	Score       int           `json:"score"`
	Grade       string        `json:"grade"`
	GeneratedAt time.Time     `json:"generated_at"`
	Counts      PostureCounts `json:"counts"`
	Full        bool          `json:"full"`
	Items       []PostureItem `json:"items"`
	Account     []PostureItem `json:"account"`
}

// SecurityPolicy mirrors internal/api's securityPolicyResource.
type SecurityPolicy struct {
	ApprovalScope        string            `json:"approval_scope"`
	MaxTokenLifetimeDays int               `json:"max_token_lifetime_days"`
	WarnUnusedDays       int               `json:"warn_unused_days"`
	DisableUnusedDays    int               `json:"disable_unused_days"`
	Sources              map[string]string `json:"sources"`
	NewDeviceApproval    bool              `json:"new_device_approval"`
	NoticeGraceDays      int               `json:"notice_grace_days"`
	// ApprovalWithoutSession is allow or hold; ApprovalChannels lists the approval paths a held sign-in has.
	ApprovalWithoutSession string   `json:"approval_without_session"`
	ApprovalChannels       []string `json:"approval_channels"`
}

// SecurityPolicyUpdate is the PUT body; nil fields keep their value.
type SecurityPolicyUpdate struct {
	ApprovalScope        *string `json:"approval_scope,omitempty"`
	MaxTokenLifetimeDays *int    `json:"max_token_lifetime_days,omitempty"`
	WarnUnusedDays       *int    `json:"warn_unused_days,omitempty"`
	DisableUnusedDays    *int    `json:"disable_unused_days,omitempty"`
	// ApprovalWithoutSession changes need a step-up proof; hold also needs a channel or ConfirmHostAccess.
	ApprovalWithoutSession *string      `json:"approval_without_session,omitempty"`
	ConfirmHostAccess      bool         `json:"confirm_host_access,omitempty"`
	StepUp                 *StepUpProof `json:"step_up,omitempty"`
}

// Session mirrors internal/api's sessionResource.
type Session struct {
	ID      string `json:"id"`
	Browser string `json:"browser"`
	IP      string `json:"ip"`
	Network string `json:"network"`
	// DeviceClass is desktop, tablet, mobile, cli or api; absent on older servers.
	DeviceClass string    `json:"device_class,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	Current     bool      `json:"current"`
	// Binding is the coarse sign-in fingerprint and last change; absent on older servers.
	Binding *SessionBinding `json:"binding,omitempty"`
}

// SessionBinding mirrors internal/api's sessionBinding: coarse values only.
type SessionBinding struct {
	Browser    string     `json:"browser"`
	Network    string     `json:"network"`
	Mismatch   string     `json:"mismatch,omitempty"`
	MismatchAt *time.Time `json:"mismatch_at,omitempty"`
}

// SessionToken is the subset of an API token the sessions view shows.
type SessionToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Abilities  []string   `json:"abilities"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

// SecuritySessions mirrors internal/api's securitySessionsResponse.
type SecuritySessions struct {
	UserID         string          `json:"user_id"`
	Self           bool            `json:"self"`
	Sessions       []Session       `json:"sessions"`
	TrustedDevices []TrustedDevice `json:"trusted_devices"`
	Tokens         []SessionToken  `json:"tokens"`
}

// RevokedSessions mirrors internal/api's revokeSessionsResponse.
type RevokedSessions struct {
	Revoked int `json:"revoked"`
}

func withUserID(path, userID string) string {
	if userID == "" {
		return path
	}
	return path + "?" + url.Values{"user_id": {userID}}.Encode()
}

// GetSecurityPosture calls GET /api/v1/security/posture.
func (c *Client) GetSecurityPosture(ctx context.Context) (SecurityPosture, error) {
	return getJSON[SecurityPosture](ctx, c, "/api/v1/security/posture")
}

// HSTSHost is one probed public host.
type HSTSHost struct {
	Host     string `json:"host"`
	Verified bool   `json:"verified"`
	Issuer   string `json:"issuer,omitempty"`
	Error    string `json:"error,omitempty"`
}

// HSTSStatus is the HSTS setting plus the trusted-certificate probe.
type HSTSStatus struct {
	Enabled  bool       `json:"enabled"`
	Ready    bool       `json:"ready"`
	Hosts    []HSTSHost `json:"hosts"`
	Warnings []string   `json:"warnings,omitempty"`
}

// GetHSTS calls GET /api/v1/security/hsts (root).
func (c *Client) GetHSTS(ctx context.Context) (HSTSStatus, error) {
	return getJSON[HSTSStatus](ctx, c, "/api/v1/security/hsts")
}

// SetHSTS calls PUT /api/v1/security/hsts (root); enabling is refused unless the probe passes.
func (c *Client) SetHSTS(ctx context.Context, enabled bool) (HSTSStatus, error) {
	var out HSTSStatus
	err := c.do(ctx, http.MethodPut, "/api/v1/security/hsts", map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// GetSecurityPolicy calls GET /api/v1/security/policy.
func (c *Client) GetSecurityPolicy(ctx context.Context) (SecurityPolicy, error) {
	return getJSON[SecurityPolicy](ctx, c, "/api/v1/security/policy")
}

// UpdateSecurityPolicy calls PUT /api/v1/security/policy (root).
func (c *Client) UpdateSecurityPolicy(ctx context.Context, in SecurityPolicyUpdate) (SecurityPolicy, error) {
	var out SecurityPolicy
	err := c.do(ctx, http.MethodPut, "/api/v1/security/policy", in, &out)
	return out, err
}

// ListSecuritySessions calls GET /api/v1/security/sessions; userID is
// empty for the caller's own account, another account needs root.
func (c *Client) ListSecuritySessions(ctx context.Context, userID string) (SecuritySessions, error) {
	return getJSON[SecuritySessions](ctx, c, withUserID("/api/v1/security/sessions", userID))
}

// RevokeSecuritySession calls DELETE /api/v1/security/sessions/{id}.
func (c *Client) RevokeSecuritySession(ctx context.Context, id, userID string) error {
	return c.del(ctx, withUserID("/api/v1/security/sessions/"+PathEscape(id), userID))
}

// RevokeOtherSecuritySessions calls POST /api/v1/security/sessions/revoke-others.
func (c *Client) RevokeOtherSecuritySessions(ctx context.Context, userID string) (RevokedSessions, error) {
	var out RevokedSessions
	err := c.do(ctx, http.MethodPost, withUserID("/api/v1/security/sessions/revoke-others", userID), struct{}{}, &out)
	return out, err
}
