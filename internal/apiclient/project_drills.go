package apiclient

import (
	"context"
	"net/http"
	"strconv"
)

// ProjectDrillPlanItem is what a recovery drill would do with one app, database or volume.
type ProjectDrillPlanItem struct {
	Kind            string  `json:"kind"`
	Name            string  `json:"name"`
	Method          *string `json:"method"`
	WillProve       bool    `json:"will_prove"`
	ReasonCode      string  `json:"reason_code,omitempty"`
	BackupAt        *string `json:"backup_at"`
	ExpectedSeconds *int64  `json:"expected_seconds"`
	// Database is the linked database of an app item, empty when unknown or hidden.
	Database string `json:"database,omitempty"`
}

// ProjectDrillPlan is the preview of a drill; it starts nothing.
type ProjectDrillPlan struct {
	Items           []ProjectDrillPlanItem `json:"items"`
	DiskNeededBytes *int64                 `json:"disk_needed_bytes"`
	CanStart        bool                   `json:"can_start"`
	BlockedReason   string                 `json:"blocked_reason,omitempty"`
}

// ProjectDrillSummary is one drill. A nil number is unknown, never zero.
type ProjectDrillSummary struct {
	ID              string  `json:"id"`
	Status          string  `json:"status"`
	Trigger         string  `json:"trigger"`
	StartedBy       string  `json:"started_by"`
	StartedAt       string  `json:"started_at"`
	FinishedAt      *string `json:"finished_at"`
	Proven          int     `json:"proven"`
	Failed          int     `json:"failed"`
	NotProven       int     `json:"not_proven"`
	MeasuredSeconds *int64  `json:"measured_seconds"`
	DataAgeSeconds  *int64  `json:"data_age_seconds"`
}

// ProjectDrillItem is one item of a drill.
type ProjectDrillItem struct {
	Kind           string  `json:"kind"`
	Name           string  `json:"name"`
	Method         *string `json:"method"`
	State          string  `json:"state"`
	ReasonCode     string  `json:"reason_code,omitempty"`
	RunID          string  `json:"run_id,omitempty"`
	RestoreSeconds *int64  `json:"restore_seconds"`
	StartSeconds   *int64  `json:"start_seconds"`
	BackupAt       *string `json:"backup_at"`
}

// ProjectDrill is a drill with its items.
type ProjectDrill struct {
	ProjectDrillSummary
	Items []ProjectDrillItem `json:"items"`
}

// ProjectDrillSchedule is the saved cadence of a project's drills.
type ProjectDrillSchedule struct {
	Every      string  `json:"every"`
	EveryHours int     `json:"every_hours"`
	NextDueAt  *string `json:"next_due_at"`
	LastError  string  `json:"last_error,omitempty"`
}

// ProjectDrillList is the drills of a project, newest first.
type ProjectDrillList struct {
	Items    []ProjectDrillSummary `json:"items"`
	Schedule *ProjectDrillSchedule `json:"schedule"`
}

func projectDrillPath(project string) string {
	// ref: 600d969fe267
	return "/api/v1/projects/" + PathEscape(project)
}

// PlanProjectDrill calls GET /api/v1/projects/{id}/drills/plan.
func (c *Client) PlanProjectDrill(ctx context.Context, project string) (ProjectDrillPlan, error) {
	return getJSON[ProjectDrillPlan](ctx, c, projectDrillPath(project)+"/drills/plan")
}

// StartProjectDrill calls POST /api/v1/projects/{id}/drills and returns the drill id.
func (c *Client) StartProjectDrill(ctx context.Context, project string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, projectDrillPath(project)+"/drills", nil, &out)
	return out.ID, err
}

// ListProjectDrills calls GET /api/v1/projects/{id}/drills; limit 0 keeps the server's default.
func (c *Client) ListProjectDrills(ctx context.Context, project string, limit int) (ProjectDrillList, error) {
	path := projectDrillPath(project) + "/drills"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return getJSON[ProjectDrillList](ctx, c, path)
}

// GetProjectDrill calls GET /api/v1/projects/{id}/drills/{drillId}.
func (c *Client) GetProjectDrill(ctx context.Context, project, id string) (ProjectDrill, error) {
	return getJSON[ProjectDrill](ctx, c, projectDrillPath(project)+"/drills/"+PathEscape(id))
}

// CancelProjectDrill calls POST /api/v1/projects/{id}/drills/{drillId}/cancel.
func (c *Client) CancelProjectDrill(ctx context.Context, project, id string) error {
	return c.do(ctx, http.MethodPost, projectDrillPath(project)+"/drills/"+PathEscape(id)+"/cancel", nil, nil)
}

// GetProjectDrillSchedule calls GET /api/v1/projects/{id}/drill-schedule.
func (c *Client) GetProjectDrillSchedule(ctx context.Context, project string) (ProjectDrillSchedule, error) {
	return getJSON[ProjectDrillSchedule](ctx, c, projectDrillPath(project)+"/drill-schedule")
}

// SetProjectDrillSchedule calls PUT /api/v1/projects/{id}/drill-schedule.
func (c *Client) SetProjectDrillSchedule(ctx context.Context, project, every string) (ProjectDrillSchedule, error) {
	var out ProjectDrillSchedule
	err := c.do(ctx, http.MethodPut, projectDrillPath(project)+"/drill-schedule", map[string]string{"every": every}, &out)
	return out, err
}
