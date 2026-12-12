package apiclient

import (
	"context"
	"net/http"
)

// ProjectRestorePointItem is one app, database or volume a point captured.
type ProjectRestorePointItem struct {
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	Volume        string `json:"volume,omitempty"`
	DeployID      string `json:"deploy_id,omitempty"`
	BackupID      string `json:"backup_id,omitempty"`
	Status        string `json:"status"`
	Error         string `json:"error,omitempty"`
	RestoreStatus string `json:"restore_status,omitempty"`
	RestoreError  string `json:"restore_error,omitempty"`
}

// ProjectRestorePoint is one project restore point as the API returns it.
type ProjectRestorePoint struct {
	ID            string                    `json:"id"`
	ProjectID     string                    `json:"project_id"`
	Label         string                    `json:"label,omitempty"`
	Status        string                    `json:"status"`
	Error         string                    `json:"error,omitempty"`
	CreatedBy     string                    `json:"created_by,omitempty"`
	CreatedAt     string                    `json:"created_at"`
	RestoredAt    string                    `json:"restored_at,omitempty"`
	RestoreStatus string                    `json:"restore_status,omitempty"`
	RestoreError  string                    `json:"restore_error,omitempty"`
	Items         []ProjectRestorePointItem `json:"items"`
}

// CreateProjectRestorePointRequest is the optional body of a create.
type CreateProjectRestorePointRequest struct {
	Label    string `json:"label,omitempty"`
	TargetID string `json:"target_id,omitempty"`
}

// RestoreProjectRestorePointRequest confirms a restore by project name.
type RestoreProjectRestorePointRequest struct {
	Confirm      string `json:"confirm"`
	AllowPartial bool   `json:"allow_partial,omitempty"`
}

func restorePointsPath(id string) string { return projectPath(id) + "/restore-points" }

// CreateProjectRestorePoint calls POST /api/v1/projects/{id}/restore-points.
func (c *Client) CreateProjectRestorePoint(ctx context.Context, id string, req CreateProjectRestorePointRequest) (ProjectRestorePoint, error) {
	// ref: a40442319463
	var out ProjectRestorePoint
	err := c.do(ctx, http.MethodPost, restorePointsPath(id), req, &out)
	return out, err
}

// ListProjectRestorePoints calls GET /api/v1/projects/{id}/restore-points.
func (c *Client) ListProjectRestorePoints(ctx context.Context, id string) ([]ProjectRestorePoint, error) {
	return getJSON[[]ProjectRestorePoint](ctx, c, restorePointsPath(id))
}

// GetProjectRestorePoint calls GET /api/v1/projects/{id}/restore-points/{pointId}.
func (c *Client) GetProjectRestorePoint(ctx context.Context, id, pointID string) (ProjectRestorePoint, error) {
	return getJSON[ProjectRestorePoint](ctx, c, restorePointsPath(id)+"/"+PathEscape(pointID))
}

// RestoreProjectRestorePoint calls POST .../restore-points/{pointId}/restore.
func (c *Client) RestoreProjectRestorePoint(ctx context.Context, id, pointID string, req RestoreProjectRestorePointRequest) (ProjectRestorePoint, error) {
	var out ProjectRestorePoint
	err := c.do(ctx, http.MethodPost, restorePointsPath(id)+"/"+PathEscape(pointID)+"/restore", req, &out)
	return out, err
}

// DeleteProjectRestorePoint calls DELETE .../restore-points/{pointId}.
func (c *Client) DeleteProjectRestorePoint(ctx context.Context, id, pointID string) error {
	return c.do(ctx, http.MethodDelete, restorePointsPath(id)+"/"+PathEscape(pointID), nil, nil)
}

// ProjectRestoreSchedule is a project's scheduled restore point settings and last run.
type ProjectRestoreSchedule struct {
	Enabled    bool   `json:"enabled"`
	Cron       string `json:"cron"`
	Keep       int    `json:"keep"`
	NextRunAt  string `json:"next_run_at,omitempty"`
	LastRunAt  string `json:"last_run_at,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	LastError  string `json:"last_error,omitempty"`
}

// PutProjectRestoreScheduleRequest replaces a project's schedule.
type PutProjectRestoreScheduleRequest struct {
	Enabled bool   `json:"enabled"`
	Cron    string `json:"cron"`
	Keep    int    `json:"keep"`
}

// GetProjectRestoreSchedule calls GET /api/v1/projects/{id}/restore-schedule.
func (c *Client) GetProjectRestoreSchedule(ctx context.Context, id string) (ProjectRestoreSchedule, error) {
	return getJSON[ProjectRestoreSchedule](ctx, c, projectPath(id)+"/restore-schedule")
}

// PutProjectRestoreSchedule calls PUT /api/v1/projects/{id}/restore-schedule.
func (c *Client) PutProjectRestoreSchedule(ctx context.Context, id string, req PutProjectRestoreScheduleRequest) (ProjectRestoreSchedule, error) {
	var out ProjectRestoreSchedule
	err := c.do(ctx, http.MethodPut, projectPath(id)+"/restore-schedule", req, &out)
	return out, err
}
