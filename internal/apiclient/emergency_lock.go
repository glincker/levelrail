package apiclient

import (
	"context"
	"net/http"
	"time"
)

// EmergencyLockState is GET /api/v1/security/emergency-lock and the unlock answer.
type EmergencyLockState struct {
	Locked   bool       `json:"locked"`
	Reason   string     `json:"reason,omitempty"`
	LockedBy string     `json:"locked_by,omitempty"`
	LockedAt *time.Time `json:"locked_at,omitempty"`
	Note     string     `json:"note,omitempty"`
}

// EmergencyLockResult is the lock answer; a 207 carries the same body with failure counts above zero.
type EmergencyLockResult struct {
	EmergencyLockState
	SessionsRevoked       int `json:"sessions_revoked"`
	SessionRevokeFailures int `json:"session_revoke_failures"`
	TokensRevoked         int `json:"tokens_revoked"`
	TokenRevokeFailures   int `json:"token_revoke_failures"`
	InternalTokensKept    int `json:"internal_tokens_kept"`
}

// EmergencyLockBody is the request for both lock and unlock.
type EmergencyLockBody struct {
	Confirm string       `json:"confirm"`
	Reason  string       `json:"reason"`
	StepUp  *StepUpProof `json:"step_up,omitempty"`
}

// GetEmergencyLock calls GET /api/v1/security/emergency-lock.
func (c *Client) GetEmergencyLock(ctx context.Context) (EmergencyLockState, error) {
	return getJSON[EmergencyLockState](ctx, c, "/api/v1/security/emergency-lock")
}

// EmergencyLock calls POST /api/v1/security/emergency-lock.
func (c *Client) EmergencyLock(ctx context.Context, body EmergencyLockBody) (EmergencyLockResult, error) {
	var out EmergencyLockResult
	err := c.do(ctx, http.MethodPost, "/api/v1/security/emergency-lock", body, &out)
	return out, err
}

// EmergencyUnlock calls POST /api/v1/security/emergency-unlock.
func (c *Client) EmergencyUnlock(ctx context.Context, body EmergencyLockBody) (EmergencyLockState, error) {
	var out EmergencyLockState
	err := c.do(ctx, http.MethodPost, "/api/v1/security/emergency-unlock", body, &out)
	return out, err
}
