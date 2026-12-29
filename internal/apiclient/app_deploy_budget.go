package apiclient

import (
	"context"
	"net/http"
)

// DeployBudget is GET and PUT /api/v1/apps/{name}/deploy-budget.
type DeployBudget struct {
	App string `json:"app"`
	// BudgetSeconds is 0 when the app has no budget.
	BudgetSeconds int64 `json:"budget_seconds"`
}

// GetDeployBudget reads an app's deploy time budget.
func (c *Client) GetDeployBudget(ctx context.Context, name string) (DeployBudget, error) {
	// ref: 249b2f101493
	return getJSON[DeployBudget](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/deploy-budget")
}

// SetDeployBudget sets an app's deploy time budget; 0 turns it off.
func (c *Client) SetDeployBudget(ctx context.Context, name string, seconds int64) (DeployBudget, error) {
	var out DeployBudget
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/deploy-budget", map[string]any{"budget_seconds": seconds}, &out)
	return out, err
}
