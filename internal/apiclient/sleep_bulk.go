package apiclient

import (
	"context"
	"net/http"
)

// SleepBulkRequest names the targets of a bulk sleep or wake.
type SleepBulkRequest struct {
	Action           string   `json:"action"`
	Apps             []string `json:"apps,omitempty"`
	Databases        []string `json:"databases,omitempty"`
	ExpectedPlanHash string   `json:"expected_plan_hash,omitempty"`
}

// SleepBulkReason says why an item is not ready or failed.
type SleepBulkReason struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// SleepBulkItem is one target, in execution order.
type SleepBulkItem struct {
	Kind             string            `json:"kind"`
	Name             string            `json:"name"`
	Wave             int               `json:"wave"`
	Status           string            `json:"status"`
	Reasons          []SleepBulkReason `json:"reasons"`
	Dependents       []string          `json:"dependents,omitempty"`
	HiddenDependents int               `json:"hidden_dependents,omitempty"`
}

// SleepBulkPlan is a dry run, or the result of an apply.
type SleepBulkPlan struct {
	Action   string          `json:"action"`
	Applied  bool            `json:"applied"`
	PlanHash string          `json:"plan_hash"`
	Items    []SleepBulkItem `json:"items"`
}

// PlanSleepBulk calls POST /api/v1/sleep/bulk/plan.
func (c *Client) PlanSleepBulk(ctx context.Context, req SleepBulkRequest) (SleepBulkPlan, error) {
	// ref: 682db56553fa
	var out SleepBulkPlan
	err := c.do(ctx, http.MethodPost, "/api/v1/sleep/bulk/plan", req, &out)
	return out, err
}

// ApplySleepBulk calls POST /api/v1/sleep/bulk.
func (c *Client) ApplySleepBulk(ctx context.Context, req SleepBulkRequest) (SleepBulkPlan, error) {
	var out SleepBulkPlan
	err := c.do(ctx, http.MethodPost, "/api/v1/sleep/bulk", req, &out)
	return out, err
}

// SleepSchedule sleeps and wakes a set of targets on cron times in a timezone.
type SleepSchedule struct {
	ID         string   `json:"id,omitempty"`
	Name       string   `json:"name"`
	Timezone   string   `json:"timezone"`
	SleepCron  string   `json:"sleep_cron,omitempty"`
	WakeCron   string   `json:"wake_cron,omitempty"`
	Apps       []string `json:"apps,omitempty"`
	Databases  []string `json:"databases,omitempty"`
	Enabled    bool     `json:"enabled"`
	NextSleep  string   `json:"next_sleep,omitempty"`
	NextWake   string   `json:"next_wake,omitempty"`
	LastRunAt  string   `json:"last_run_at,omitempty"`
	LastResult string   `json:"last_result,omitempty"`
}

// ListSleepSchedules calls GET /api/v1/sleep/schedules.
func (c *Client) ListSleepSchedules(ctx context.Context) ([]SleepSchedule, error) {
	return getJSON[[]SleepSchedule](ctx, c, "/api/v1/sleep/schedules")
}

// CreateSleepSchedule calls POST /api/v1/sleep/schedules.
func (c *Client) CreateSleepSchedule(ctx context.Context, s SleepSchedule) (SleepSchedule, error) {
	var out SleepSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/sleep/schedules", s, &out)
	return out, err
}

// DeleteSleepSchedule calls DELETE /api/v1/sleep/schedules/{id}.
func (c *Client) DeleteSleepSchedule(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/sleep/schedules/"+PathEscape(id), nil, nil)
}

// SleepSchedulePatch lists only the fields to change; nil fields stay as stored.
type SleepSchedulePatch struct {
	Name      *string   `json:"name,omitempty"`
	Timezone  *string   `json:"timezone,omitempty"`
	SleepCron *string   `json:"sleep_cron,omitempty"`
	WakeCron  *string   `json:"wake_cron,omitempty"`
	Apps      *[]string `json:"apps,omitempty"`
	Databases *[]string `json:"databases,omitempty"`
}

// SleepScheduleRun is the schedule after a run now, with the plan that ran.
type SleepScheduleRun struct {
	Schedule SleepSchedule `json:"schedule"`
	Plan     SleepBulkPlan `json:"plan"`
}

// UpdateSleepSchedule calls PATCH /api/v1/sleep/schedules/{id}.
func (c *Client) UpdateSleepSchedule(ctx context.Context, id string, patch SleepSchedulePatch) (SleepSchedule, error) {
	var out SleepSchedule
	err := c.do(ctx, http.MethodPatch, "/api/v1/sleep/schedules/"+PathEscape(id), patch, &out)
	return out, err
}

// PauseSleepSchedule calls POST /api/v1/sleep/schedules/{id}/pause.
func (c *Client) PauseSleepSchedule(ctx context.Context, id string) (SleepSchedule, error) {
	var out SleepSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/sleep/schedules/"+PathEscape(id)+"/pause", nil, &out)
	return out, err
}

// ResumeSleepSchedule calls POST /api/v1/sleep/schedules/{id}/resume.
func (c *Client) ResumeSleepSchedule(ctx context.Context, id string) (SleepSchedule, error) {
	var out SleepSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/sleep/schedules/"+PathEscape(id)+"/resume", nil, &out)
	return out, err
}

// RunSleepSchedule calls POST /api/v1/sleep/schedules/{id}/run with the caller's own rights.
func (c *Client) RunSleepSchedule(ctx context.Context, id, action string) (SleepScheduleRun, error) {
	var out SleepScheduleRun
	err := c.do(ctx, http.MethodPost, "/api/v1/sleep/schedules/"+PathEscape(id)+"/run", map[string]string{"action": action}, &out)
	return out, err
}
