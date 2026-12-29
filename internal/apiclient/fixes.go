package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// FixChange is one thing a fix would do.
type FixChange struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
}

// FixAttempt is one recorded apply or re-check.
type FixAttempt struct {
	Outcome string `json:"outcome"`
	Detail  string `json:"detail"`
	At      string `json:"at"`
	Actor   string `json:"actor"`
}

// FixParam is the one input a fix may ask for.
type FixParam struct {
	Name    string `json:"name"`
	Default string `json:"default,omitempty"`
}

// Fix is a fix as GET /api/v1/fixes returns it.
type Fix struct {
	ID       string       `json:"id"`
	CheckID  string       `json:"check_id"`
	Subject  string       `json:"subject"`
	Title    string       `json:"title"`
	Why      string       `json:"why"`
	Risk     string       `json:"risk"`
	State    string       `json:"state"`
	Kind     string       `json:"kind"`
	Failing  bool         `json:"failing"`
	Detail   string       `json:"detail"`
	Reason   string       `json:"reason,omitempty"`
	Blocked  string       `json:"blocked,omitempty"`
	Command  string       `json:"command,omitempty"`
	Changes  []FixChange  `json:"changes"`
	Param    *FixParam    `json:"param,omitempty"`
	Attempts []FixAttempt `json:"attempts"`
}

// FixResult is POST /api/v1/fixes/{id}/apply's body.
type FixResult struct {
	FixID   string `json:"fix_id"`
	Outcome string `json:"outcome"`
	Detail  string `json:"detail"`
	View    Fix    `json:"view"`
}

// ListFixes calls GET /api/v1/fixes.
func (c *Client) ListFixes(ctx context.Context, subject string, all bool) ([]Fix, error) {
	q := url.Values{}
	if subject != "" {
		q.Set("subject", subject)
	}
	if all {
		q.Set("all", "1")
	}
	var out struct {
		Fixes []Fix `json:"fixes"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/fixes?"+q.Encode(), nil, &out)
	return out.Fixes, err
}

// PreviewFix calls POST /api/v1/fixes/{id}/preview.
func (c *Client) PreviewFix(ctx context.Context, id string) (Fix, error) {
	var out Fix
	err := c.do(ctx, http.MethodPost, "/api/v1/fixes/"+url.PathEscape(id)+"/preview", map[string]string{}, &out)
	return out, err
}

// ApplyFix calls POST /api/v1/fixes/{id}/apply.
func (c *Client) ApplyFix(ctx context.Context, id string, params map[string]string) (FixResult, error) {
	var out FixResult
	err := c.do(ctx, http.MethodPost, "/api/v1/fixes/"+url.PathEscape(id)+"/apply", map[string]any{"params": params}, &out)
	return out, err
}

// ApplyFixConfirmed is ApplyFix for a fix that deletes data, after the caller confirmed it.
func (c *Client) ApplyFixConfirmed(ctx context.Context, id string, params map[string]string) (FixResult, error) {
	var out FixResult
	err := c.do(ctx, http.MethodPost, "/api/v1/fixes/"+url.PathEscape(id)+"/apply", map[string]any{"params": params, "confirm": true}, &out)
	return out, err
}

// StandingFix is a fix that may apply without a click.
type StandingFix struct {
	FixID     string `json:"fix_id"`
	Title     string `json:"title"`
	Enabled   bool   `json:"enabled"`
	Status    string `json:"status,omitempty"`
	Message   string `json:"message,omitempty"`
	AppliedAt string `json:"applied_at,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`
}

// ListStandingFixes calls GET /api/v1/fixes/standing.
func (c *Client) ListStandingFixes(ctx context.Context) ([]StandingFix, error) {
	var out struct {
		Fixes []StandingFix `json:"fixes"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/fixes/standing", nil, &out)
	return out.Fixes, err
}

// SetStandingFix calls PUT /api/v1/fixes/standing.
func (c *Client) SetStandingFix(ctx context.Context, id string, enabled bool) (StandingFix, error) {
	var out StandingFix
	err := c.do(ctx, http.MethodPut, "/api/v1/fixes/standing", map[string]any{"fix_id": id, "enabled": enabled}, &out)
	return out, err
}
