package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// EnvironmentPromoteApp is one app row of a bulk environment promote.
type EnvironmentPromoteApp struct {
	SourceApp string `json:"source_app"`
	TargetApp string `json:"target_app,omitempty"`
	FromImage string `json:"from_image"`
	ToImage   string `json:"to_image,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	// ScheduledDeployID is the target app's scheduled deploy when run_at was set.
	ScheduledDeployID string `json:"scheduled_deploy_id,omitempty"`
}

// EnvironmentPromotePreview is GET .../environments/promote-preview.
type EnvironmentPromotePreview struct {
	ProjectID         string                  `json:"project_id"`
	Apps              []EnvironmentPromoteApp `json:"apps"`
	Changed           int                     `json:"changed"`
	NeedsApproval     bool                    `json:"needs_approval"`
	NeedsConfirmation bool                    `json:"needs_confirmation"`
}

// EnvironmentPromoteRequest is the body of POST .../environments/promote.
type EnvironmentPromoteRequest struct {
	From       string `json:"from"`
	To         string `json:"to"`
	Confirm    bool   `json:"confirm,omitempty"`
	IncludeEnv bool   `json:"include_env,omitempty"`
	Force      bool   `json:"force,omitempty"`
	// RunAt (RFC 3339) schedules the promotions instead of running them now.
	RunAt string `json:"run_at,omitempty"`
}

// EnvironmentPromoteResult is the outcome of a bulk promote.
type EnvironmentPromoteResult struct {
	BatchID   string                  `json:"batch_id,omitempty"`
	Apps      []EnvironmentPromoteApp `json:"apps"`
	Promoted  int                     `json:"promoted"`
	Pending   int                     `json:"pending"`
	Scheduled int                     `json:"scheduled,omitempty"`
}

// ApprovalBatchResult is the outcome of approving a whole batch.
type ApprovalBatchResult struct {
	BatchID  string `json:"batch_id"`
	Approved []struct {
		ID          string `json:"id"`
		ServiceName string `json:"service_name"`
	} `json:"approved"`
	Failed []struct {
		ID    string `json:"id"`
		Error string `json:"error"`
	} `json:"failed,omitempty"`
}

// AppDrift is GET /api/v1/apps/{name}/drift.
type AppDrift struct {
	AppName          string `json:"app_name"`
	Drifted          bool   `json:"drifted"`
	BaselineDeployID string `json:"baseline_deploy_id,omitempty"`
	Changes          []struct {
		Field string `json:"field"`
		From  string `json:"from"`
		To    string `json:"to"`
	} `json:"changes"`
	EnvChanges []struct {
		Key    string `json:"key"`
		Status string `json:"status"`
	} `json:"env_changes"`
}

// PreviewEnvironmentPromote calls GET /api/v1/projects/{id}/environments/promote-preview.
func (c *Client) PreviewEnvironmentPromote(ctx context.Context, projectID, from, to string) (EnvironmentPromotePreview, error) {
	q := url.Values{"from": {from}, "to": {to}}
	return getJSON[EnvironmentPromotePreview](ctx, c, "/api/v1/projects/"+url.PathEscape(projectID)+"/environments/promote-preview?"+q.Encode())
}

// PromoteEnvironment calls POST /api/v1/projects/{id}/environments/promote.
func (c *Client) PromoteEnvironment(ctx context.Context, projectID string, req EnvironmentPromoteRequest) (EnvironmentPromoteResult, error) {
	var out EnvironmentPromoteResult
	err := c.do(ctx, http.MethodPost, "/api/v1/projects/"+url.PathEscape(projectID)+"/environments/promote", req, &out)
	return out, err
}

// ApproveDeployApprovalBatch calls POST /api/v1/deploy-approvals/batches/{batch}/approve.
func (c *Client) ApproveDeployApprovalBatch(ctx context.Context, batch string) (ApprovalBatchResult, error) {
	var out ApprovalBatchResult
	err := c.do(ctx, http.MethodPost, "/api/v1/deploy-approvals/batches/"+url.PathEscape(batch)+"/approve", struct{}{}, &out)
	return out, err
}

// GetAppDrift calls GET /api/v1/apps/{name}/drift.
func (c *Client) GetAppDrift(ctx context.Context, name string) (AppDrift, error) {
	return getJSON[AppDrift](ctx, c, "/api/v1/apps/"+url.PathEscape(name)+"/drift")
}
