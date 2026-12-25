package apiclient

import (
	"context"
	"net/http"
)

// Outcomes of one schedule in an apply.
const (
	SpreadApplied    = "applied"
	SpreadWouldApply = "would_apply"
	SpreadChanged    = "changed"
	SpreadRefused    = "refused"
)

// SpreadRow is one schedule in a spread plan. NewCron is empty when it stays.
type SpreadRow struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Target   string `json:"target"`
	Label    string `json:"label,omitempty"`
	Server   string `json:"server,omitempty"`
	Timezone string `json:"timezone"`
	OldCron  string `json:"old_cron"`
	NewCron  string `json:"new_cron,omitempty"`
	OldNext  string `json:"old_next,omitempty"`
	NewNext  string `json:"new_next,omitempty"`
	// Reason says why it stays.
	Reason   string   `json:"reason,omitempty"`
	Warnings []string `json:"warnings"`
	// Selected is false for a row that must be picked by hand.
	Selected bool `json:"selected"`
}

// SpreadSpot is a minute in which many schedules start on one server.
type SpreadSpot struct {
	Server string   `json:"server,omitempty"`
	Time   string   `json:"time"`
	Count  int      `json:"count"`
	IDs    []string `json:"ids"`
}

// SchedulePressure says where schedules start together. Load is counted in starts.
type SchedulePressure struct {
	Timezone  string       `json:"timezone"`
	Window    string       `json:"window"`
	Threshold int          `json:"threshold"`
	Basis     string       `json:"basis"`
	Total     int          `json:"total"`
	Hidden    int          `json:"hidden"`
	Hours     []int        `json:"hours"`
	Spots     []SpreadSpot `json:"spots"`
}

// SpreadPlanRequest narrows a plan. Empty fields take the server's settings.
type SpreadPlanRequest struct {
	Window string   `json:"window,omitempty"`
	Kinds  []string `json:"kinds,omitempty"`
}

// SpreadPlan is the proposed new times. PlanHash covers Rows.
type SpreadPlan struct {
	Pressure SchedulePressure `json:"pressure"`
	Rows     []SpreadRow      `json:"rows"`
	PlanHash string           `json:"plan_hash"`
}

// SpreadApplyRequest applies a plan, or an undo, which has the same shape.
type SpreadApplyRequest struct {
	Rows     []SpreadRow `json:"rows"`
	PlanHash string      `json:"plan_hash"`
	// Only names the rows to apply; empty applies the selected ones.
	Only   []string `json:"only,omitempty"`
	DryRun bool     `json:"dry_run,omitempty"`
}

// SpreadOutcome is what happened to one row.
type SpreadOutcome struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

// SpreadApplyResult lists every outcome. Undo restores the applied rows.
type SpreadApplyResult struct {
	Items []SpreadOutcome     `json:"items"`
	Undo  *SpreadApplyRequest `json:"undo,omitempty"`
}

// SchedulePressure calls GET /api/v1/schedules/pressure.
func (c *Client) SchedulePressure(ctx context.Context) (SchedulePressure, error) {
	// ref: 9d60f086fbd9
	return getJSON[SchedulePressure](ctx, c, "/api/v1/schedules/pressure")
}

// PlanScheduleSpread calls POST /api/v1/schedules/spread/plan.
func (c *Client) PlanScheduleSpread(ctx context.Context, req SpreadPlanRequest) (SpreadPlan, error) {
	var out SpreadPlan
	err := c.do(ctx, http.MethodPost, "/api/v1/schedules/spread/plan", req, &out)
	return out, err
}

// ApplyScheduleSpread calls POST /api/v1/schedules/spread/apply.
func (c *Client) ApplyScheduleSpread(ctx context.Context, req SpreadApplyRequest) (SpreadApplyResult, error) {
	var out SpreadApplyResult
	err := c.do(ctx, http.MethodPost, "/api/v1/schedules/spread/apply", req, &out)
	return out, err
}
