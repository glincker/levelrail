package apiclient

import (
	"context"
	"net/url"
	"time"
)

// DeployLogMatch is one matching deploy log line, masked.
type DeployLogMatch struct {
	DeployID  string    `json:"deploy_id"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"started_at"`
	Stream    string    `json:"stream"`
	Line      int       `json:"line"`
	Text      string    `json:"text"`
}

// DeployLogSearch is the result of a search over an app's recent deploy logs.
type DeployLogSearch struct {
	App       string           `json:"app"`
	Query     string           `json:"query"`
	Searched  int              `json:"searched"`
	Matches   []DeployLogMatch `json:"matches"`
	Truncated bool             `json:"truncated"`
}

// SearchDeployLogs searches the logs of an app's newest deploys.
func (c *Client) SearchDeployLogs(ctx context.Context, app, query string) (DeployLogSearch, error) {
	return getJSON[DeployLogSearch](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/deploy-log-search?q="+url.QueryEscape(query))
}
