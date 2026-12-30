package apiclient

import (
	"context"
	"strconv"
)

// ConnectionBudget is what the linked apps can open against one database's limit.
type ConnectionBudget struct {
	Database string `json:"database"`
	Status   string `json:"status"`
	Message  string `json:"message"`
}

// AppConnectionBudget is GET .../connection-budget.
type AppConnectionBudget struct {
	Databases []ConnectionBudget `json:"databases"`
}

// GetAppConnectionBudget calls GET /api/v1/apps/{name}/connection-budget for a replica count.
func (c *Client) GetAppConnectionBudget(ctx context.Context, name string, replicas int) (AppConnectionBudget, error) {
	// ref: c5b89483a96d
	return getJSON[AppConnectionBudget](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/connection-budget?replicas="+strconv.Itoa(replicas))
}
