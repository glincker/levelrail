package apiclient

import (
	"context"
	"net/http"
	"time"
)

// BranchRefresh is the body of GET /databases/{name}/branches/{branch}/refresh.
type BranchRefresh struct {
	Available   bool                   `json:"available"`
	Reason      string                 `json:"reason,omitempty"`
	Masked      bool                   `json:"masked"`
	MinInterval string                 `json:"min_interval"`
	Schedule    *BranchRefreshSchedule `json:"schedule,omitempty"`
	Runs        []BranchRefreshRun     `json:"runs"`
}

// BranchRefreshSchedule says when a branch is refreshed from its parent.
type BranchRefreshSchedule struct {
	Cron         string     `json:"cron"`
	Timezone     string     `json:"timezone"`
	Enabled      bool       `json:"enabled"`
	PausedReason string     `json:"paused_reason,omitempty"`
	NewColumns   []string   `json:"new_columns,omitempty"`
	NextRunAt    *time.Time `json:"next_run_at,omitempty"`
}

// BranchRefreshRun is one refresh, scheduled or started by hand.
type BranchRefreshRun struct {
	ID             string     `json:"id"`
	StartedBy      string     `json:"started_by"`
	DueAt          time.Time  `json:"due_at"`
	Status         string     `json:"status"`
	Reason         string     `json:"reason,omitempty"`
	RulesetVersion int        `json:"ruleset_version,omitempty"`
	DurationMs     int64      `json:"duration_ms"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
}

// SetBranchRefreshRequest is the body of the schedule call. Confirm is the branch name.
type SetBranchRefreshRequest struct {
	Cron     string `json:"cron"`
	Timezone string `json:"timezone,omitempty"`
	Confirm  string `json:"confirm"`
}

// GetBranchRefresh calls GET /api/v1/databases/{name}/branches/{branch}/refresh.
func (c *Client) GetBranchRefresh(ctx context.Context, db, branch string) (BranchRefresh, error) {
	// ref: 671b2be640c6
	return getJSON[BranchRefresh](ctx, c, branchPath(db, branch)+"/refresh")
}

// SetBranchRefresh calls PUT /api/v1/databases/{name}/branches/{branch}/refresh with a schedule.
func (c *Client) SetBranchRefresh(ctx context.Context, db, branch string, req SetBranchRefreshRequest) (BranchRefresh, error) {
	var out BranchRefresh
	err := c.do(ctx, http.MethodPut, branchPath(db, branch)+"/refresh", req, &out)
	return out, err
}

// PauseBranchRefresh calls PUT /api/v1/databases/{name}/branches/{branch}/refresh to turn the schedule off.
func (c *Client) PauseBranchRefresh(ctx context.Context, db, branch string) (BranchRefresh, error) {
	var out BranchRefresh
	err := c.do(ctx, http.MethodPut, branchPath(db, branch)+"/refresh", map[string]bool{"enabled": false}, &out)
	return out, err
}

// DeleteBranchRefresh calls DELETE /api/v1/databases/{name}/branches/{branch}/refresh. The branch keeps its data.
func (c *Client) DeleteBranchRefresh(ctx context.Context, db, branch string) error {
	return c.del(ctx, branchPath(db, branch)+"/refresh")
}

// RunBranchRefresh calls POST /api/v1/databases/{name}/branches/{branch}/refresh/run. Confirm is the branch name.
func (c *Client) RunBranchRefresh(ctx context.Context, db, branch, confirm string) (BranchRefreshRun, error) {
	var out BranchRefreshRun
	err := c.do(ctx, http.MethodPost, branchPath(db, branch)+"/refresh/run", map[string]string{"confirm": confirm}, &out)
	return out, err
}
