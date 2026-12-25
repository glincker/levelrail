package apiclient

import (
	"context"
	"net/http"
	"time"
)

// LogHole is one range of lines a drain never received.
type LogHole struct {
	From  time.Time `json:"from"`
	To    time.Time `json:"to"`
	Lines int64     `json:"lines"`
}

// LogResendPlan is what a resend of missed lines would do.
type LogResendPlan struct {
	AppName  string     `json:"app_name"`
	Type     string     `json:"type"`
	Host     string     `json:"host"`
	Holes    []LogHole  `json:"holes"`
	Lines    int64      `json:"lines"`
	First    *time.Time `json:"first,omitempty"`
	Last     *time.Time `json:"last,omitempty"`
	Expired  bool       `json:"expired,omitempty"`
	MaxLines int        `json:"max_lines"`
	PlanID   string     `json:"plan_id"`
}

// LogResendStatus is the progress of the latest run.
type LogResendStatus struct {
	State       string     `json:"state"`
	Sent        int64      `json:"sent"`
	Total       int64      `json:"total"`
	Error       string     `json:"error,omitempty"`
	ResumeSince *time.Time `json:"resume_since,omitempty"`
	Until       *time.Time `json:"until,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// LogResendRequest asks for a plan (DryRun) or starts the run the plan showed (PlanID).
type LogResendRequest struct {
	Since  *time.Time `json:"since,omitempty"`
	Until  *time.Time `json:"until,omitempty"`
	DryRun bool       `json:"dry_run,omitempty"`
	PlanID string     `json:"plan_id,omitempty"`
}

func logDrainPath(app, sub string) string {
	// ref: 74509094787e
	return "/api/v1/apps/" + PathEscape(app) + "/log-drain/" + sub
}

// GetMissedLogs calls GET /api/v1/apps/{name}/log-drain/missed.
func (c *Client) GetMissedLogs(ctx context.Context, app string) (LogResendPlan, error) {
	return getJSON[LogResendPlan](ctx, c, logDrainPath(app, "missed"))
}

// PlanLogResend calls the resend route as a dry run.
func (c *Client) PlanLogResend(ctx context.Context, app string, req LogResendRequest) (LogResendPlan, error) {
	req.DryRun = true
	var out LogResendPlan
	err := c.do(ctx, http.MethodPost, logDrainPath(app, "resend"), req, &out)
	return out, err
}

// StartLogResend calls POST /api/v1/apps/{name}/log-drain/resend.
func (c *Client) StartLogResend(ctx context.Context, app string, req LogResendRequest) (LogResendStatus, error) {
	req.DryRun = false
	var out LogResendStatus
	err := c.do(ctx, http.MethodPost, logDrainPath(app, "resend"), req, &out)
	return out, err
}

// StopLogResend calls DELETE /api/v1/apps/{name}/log-drain/resend.
func (c *Client) StopLogResend(ctx context.Context, app string) (LogResendStatus, error) {
	var out LogResendStatus
	err := c.do(ctx, http.MethodDelete, logDrainPath(app, "resend"), nil, &out)
	return out, err
}

// GetLogResend calls GET /api/v1/apps/{name}/log-drain/resend.
func (c *Client) GetLogResend(ctx context.Context, app string) (LogResendStatus, error) {
	return getJSON[LogResendStatus](ctx, c, logDrainPath(app, "resend"))
}
