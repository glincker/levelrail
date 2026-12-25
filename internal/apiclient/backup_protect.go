package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// BackupProtectRequest selects the target and schedule of a protect plan; zero values use the instance defaults.
type BackupProtectRequest struct {
	TargetID   string        `json:"target_id,omitempty"`
	Schedule   string        `json:"schedule,omitempty"`
	Retain     int           `json:"retain,omitempty"`
	RetainDays int           `json:"retain_days,omitempty"`
	Only       []ProtectItem `json:"only,omitempty"`
	// Recipes are the reviewed backup recipes to apply with the schedules.
	Recipes []BackupProtectRecipe `json:"recipes,omitempty"`
}

// BackupProtectRecipe names one reviewed recipe by the fingerprint the plan showed.
type BackupProtectRecipe struct {
	AppName     string `json:"app_name"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
}

// BackupProtectItem mirrors internal/api's backupProtectItem.
type BackupProtectItem struct {
	Action     string `json:"action"`
	Kind       string `json:"kind"`
	AppName    string `json:"app_name,omitempty"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	BackupID   string `json:"backup_id,omitempty"`
	DrillID    string `json:"drill_id,omitempty"`
	ApprovalID string `json:"approval_id,omitempty"`
	// Recipe is the backup recipe offered with a new volume schedule.
	Recipe           *BackupRecipe `json:"recipe,omitempty"`
	RecipeStatus     string        `json:"recipe_status,omitempty"`
	RecipeReason     string        `json:"recipe_reason,omitempty"`
	RecipeApprovalID string        `json:"recipe_approval_id,omitempty"`
}

// BackupProtectGap mirrors internal/api's backupProtectGap.
type BackupProtectGap struct {
	Kind    string `json:"kind,omitempty"`
	AppName string `json:"app_name,omitempty"`
	Name    string `json:"name,omitempty"`
	Code    string `json:"code"`
	Text    string `json:"text"`
}

// BackupProtectReport mirrors internal/api's backupProtectReport.
type BackupProtectReport struct {
	Applied bool `json:"applied"`
	Target  *struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Provider string `json:"provider"`
		Location string `json:"location"`
		Warning  string `json:"warning,omitempty"`
	} `json:"target,omitempty"`
	Schedule   string              `json:"schedule"`
	Retain     int                 `json:"retain"`
	RetainDays int                 `json:"retain_days"`
	Items      []BackupProtectItem `json:"items"`
	Gaps       []BackupProtectGap  `json:"gaps"`
	Notes      []string            `json:"notes"`
}

// PlanBackupProtect calls GET /api/v1/backups/protect/plan; nothing changes.
func (c *Client) PlanBackupProtect(ctx context.Context, req BackupProtectRequest) (BackupProtectReport, error) {
	// ref: c73edc26d243
	q := url.Values{}
	if req.TargetID != "" {
		q.Set("target_id", req.TargetID)
	}
	if req.Schedule != "" {
		q.Set("schedule", req.Schedule)
	}
	if req.Retain != 0 {
		q.Set("retain", strconv.Itoa(req.Retain))
	}
	if req.RetainDays != 0 {
		q.Set("retain_days", strconv.Itoa(req.RetainDays))
	}
	path := "/api/v1/backups/protect/plan"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[BackupProtectReport](ctx, c, path)
}

// ApplyBackupProtect calls POST /api/v1/backups/protect.
func (c *Client) ApplyBackupProtect(ctx context.Context, req BackupProtectRequest) (BackupProtectReport, error) {
	var out BackupProtectReport
	err := c.do(ctx, http.MethodPost, "/api/v1/backups/protect", req, &out)
	return out, err
}
