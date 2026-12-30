package apiclient

import (
	"context"
	"net/url"
)

// DeployQueryStatement is a statement that got new or slower since a deploy.
type DeployQueryStatement struct {
	ID           string   `json:"id"`
	Query        string   `json:"query"`
	Change       string   `json:"change"`
	Calls        int64    `json:"calls"`
	MeanMs       float64  `json:"mean_ms"`
	BeforeMeanMs *float64 `json:"before_mean_ms"`
}

// DeployQueryDatabase is the comparison of one linked database.
type DeployQueryDatabase struct {
	Database   string                 `json:"database"`
	Status     string                 `json:"status"`
	ReasonCode string                 `json:"reason_code,omitempty"`
	BaselineAt *string                `json:"baseline_at"`
	UntilAt    *string                `json:"until_at"`
	Compared   int                    `json:"compared"`
	Statements []DeployQueryStatement `json:"statements"`
}

// DeployQueries is the reply of GET /api/v1/apps/{name}/deploys/{deployId}/queries.
type DeployQueries struct {
	App       string                `json:"app"`
	DeployID  string                `json:"deploy_id"`
	MinCalls  int                   `json:"min_calls"`
	Databases []DeployQueryDatabase `json:"databases"`
}

// GetDeployQueries compares database statements since a deploy; deployID may be "latest".
func (c *Client) GetDeployQueries(ctx context.Context, app, deployID string) (DeployQueries, error) {
	// ref: bcd09d2a0693
	return getJSON[DeployQueries](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/deploys/"+url.PathEscape(deployID)+"/queries")
}
