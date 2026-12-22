package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// SpendBudget is one spend lock row; money is a decimal string, never a float.
type SpendBudget struct {
	ID                   string `json:"id"`
	ScopeType            string `json:"scope_type"`
	ScopeID              string `json:"scope_id"`
	Provider             string `json:"provider"`
	Period               string `json:"period"`
	Amount               string `json:"amount"`
	Currency             string `json:"currency"`
	Enforcement          string `json:"enforcement"`
	WarnThresholdPercent int    `json:"warn_threshold_percent"`
	MaxPricePerServer    string `json:"max_price_per_server"`
	Note                 string `json:"note"`
	Version              int    `json:"version"`
	UpdatedAt            string `json:"updated_at"`
}

// SpendBudgetPut is the upsert body; Version of 0 skips the stale write check.
type SpendBudgetPut struct {
	ScopeType            string `json:"scope_type"`
	ScopeID              string `json:"scope_id,omitempty"`
	Provider             string `json:"provider,omitempty"`
	Amount               string `json:"amount"`
	Currency             string `json:"currency"`
	Enforcement          string `json:"enforcement,omitempty"`
	WarnThresholdPercent int    `json:"warn_threshold_percent,omitempty"`
	MaxPricePerServer    string `json:"max_price_per_server,omitempty"`
	Note                 string `json:"note,omitempty"`
	Version              int    `json:"version,omitempty"`
}

// SpendBudgetServer is one server counted against a budget.
type SpendBudgetServer struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Size         string `json:"size"`
	Provider     string `json:"provider"`
	MonthlyPrice string `json:"monthly_price"`
	Currency     string `json:"currency"`
	CreatedAt    string `json:"created_at"`
}

// SpendBudgetRow is the spend of one scope.
type SpendBudgetRow struct {
	BudgetID          string              `json:"budget_id"`
	ScopeType         string              `json:"scope_type"`
	ScopeID           string              `json:"scope_id"`
	Provider          string              `json:"provider"`
	Amount            string              `json:"amount"`
	Currency          string              `json:"currency"`
	Committed         string              `json:"committed"`
	Remaining         string              `json:"remaining"`
	Percent           int                 `json:"percent"`
	State             string              `json:"state"`
	Enforcement       string              `json:"enforcement"`
	Version           int                 `json:"version"`
	UnpricedServers   int                 `json:"unpriced_servers"`
	Servers           []SpendBudgetServer `json:"servers"`
	ServersRestricted bool                `json:"servers_restricted"`
	Applies           bool                `json:"applies"`
}

// SpendBudgetSummary lists the scopes the caller may see.
type SpendBudgetSummary struct {
	Note   string           `json:"note"`
	Scopes []SpendBudgetRow `json:"scopes"`
}

// ListSpendBudgets returns the budgets the caller may see.
func (c *Client) ListSpendBudgets(ctx context.Context) ([]SpendBudget, error) {
	// ref: ac1b73f06da6
	out, err := getJSON[struct {
		Items []SpendBudget `json:"items"`
	}](ctx, c, "/api/v1/spend-budgets")
	return out.Items, err
}

// PutSpendBudget creates or updates the budget of one scope and provider.
func (c *Client) PutSpendBudget(ctx context.Context, in SpendBudgetPut) (SpendBudget, error) {
	var out SpendBudget
	err := c.do(ctx, http.MethodPut, "/api/v1/spend-budgets", in, &out)
	return out, err
}

// DeleteSpendBudget removes one budget by id.
func (c *Client) DeleteSpendBudget(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/spend-budgets/"+url.PathEscape(id), nil, nil)
}

// SpendBudgetSummary returns committed spend per visible scope.
func (c *Client) SpendBudgetSummary(ctx context.Context) (SpendBudgetSummary, error) {
	return getJSON[SpendBudgetSummary](ctx, c, "/api/v1/spend-budgets/summary")
}
