package apiclient

import (
	"context"
	"net/http"
	"time"
)

// DeployAISummaryText is the AI cause and next step stored for one failed deploy.
type DeployAISummaryText struct {
	DeployID  string    `json:"deploy_id"`
	AppName   string    `json:"app_name"`
	Status    string    `json:"status"`
	Cause     string    `json:"cause,omitempty"`
	NextStep  string    `json:"next_step,omitempty"`
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// DeployAISummary mirrors GET and POST /api/v1/deploys/{id}/ai-summary.
type DeployAISummary struct {
	DeployID   string               `json:"deploy_id"`
	Enabled    bool                 `json:"enabled"`
	Configured bool                 `json:"configured"`
	Failed     bool                 `json:"failed"`
	State      string               `json:"state"`
	Summary    *DeployAISummaryText `json:"summary"`
}

// DeployAISummary returns the stored AI summary of a deploy and whether one can be made.
func (c *Client) DeployAISummary(ctx context.Context, id string) (DeployAISummary, error) {
	return getJSON[DeployAISummary](ctx, c, "/api/v1/deploys/"+PathEscape(id)+"/ai-summary")
}

// GenerateDeployAISummary summarizes a failed deploy now, replacing any earlier summary.
func (c *Client) GenerateDeployAISummary(ctx context.Context, id string) (DeployAISummary, error) {
	var out DeployAISummary
	err := c.do(ctx, http.MethodPost, "/api/v1/deploys/"+PathEscape(id)+"/ai-summary", nil, &out)
	return out, err
}
