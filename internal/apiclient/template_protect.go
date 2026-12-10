package apiclient

import (
	"context"
	"net/http"
)

// TemplateProtectRequest asks a template install to schedule backups; empty fields take the server defaults.
type TemplateProtectRequest struct {
	TargetID   string `json:"target_id,omitempty"`
	Schedule   string `json:"schedule,omitempty"`
	Retain     int    `json:"retain,omitempty"`
	RetainDays int    `json:"retain_days,omitempty"`
}

// TemplateProtectTarget is the backup target the schedules use; Warning is set for local only storage.
type TemplateProtectTarget struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Location string `json:"location"`
	Warning  string `json:"warning,omitempty"`
}

// TemplateProtectItem is the outcome for one volume or database.
type TemplateProtectItem struct {
	Kind   string `json:"kind"`
	App    string `json:"app"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	Note   string `json:"note,omitempty"`
	// ApprovalID is set when Status is "pending_approval"; retrying would only add another request.
	ApprovalID string `json:"approval_id,omitempty"`
}

// TemplateInstallProtection is the backup report of a template install or its dry run.
type TemplateInstallProtection struct {
	Target            *TemplateProtectTarget `json:"target,omitempty"`
	TargetGap         string                 `json:"target_gap,omitempty"`
	Schedule          string                 `json:"schedule"`
	Retain            int                    `json:"retain"`
	RetainDays        int                    `json:"retain_days"`
	Items             []TemplateProtectItem  `json:"items"`
	AutoProtectActive bool                   `json:"auto_protect_active"`
	Notes             []string               `json:"notes,omitempty"`
}

// TemplateInstallPlan is the dry run of a template install with protection.
type TemplateInstallPlan struct {
	Name       string                    `json:"name"`
	Services   []string                  `json:"services"`
	Protection TemplateInstallProtection `json:"protection"`
	// ManagedDatabase names the managed database an install would create.
	ManagedDatabase string `json:"managed_database,omitempty"`
}

// PlanTemplateInstall calls POST /api/v1/service-templates/{id}/install/plan, which changes nothing.
func (c *Client) PlanTemplateInstall(ctx context.Context, id string, req TemplateInstallRequest) (TemplateInstallPlan, error) {
	// ref: 6810326ec979
	var out TemplateInstallPlan
	err := c.do(ctx, http.MethodPost, "/api/v1/service-templates/"+PathEscape(id)+"/install/plan", req, &out)
	return out, err
}
