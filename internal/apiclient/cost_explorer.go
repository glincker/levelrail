package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/costbudget"
	"github.com/glincker/levelrail/internal/usagecost"
)

// CostExploration is GET /api/v1/costs/explore.
type CostExploration struct {
	usagecost.Exploration
	Granularity        string                  `json:"granularity"`
	Currency           string                  `json:"currency"`
	Period             usagecost.Period        `json:"period"`
	Labels             map[string]string       `json:"labels"`
	Forecast           *usagecost.Band         `json:"forecast,omitempty"`
	Servers            []usagecost.ServerShare `json:"servers"`
	Configured         bool                    `json:"configured"`
	TelemetryAvailable bool                    `json:"telemetry_available"`
	GeneratedAt        string                  `json:"generated_at"`
}

// CostExploreQuery selects what the explorer aggregates.
type CostExploreQuery struct {
	GroupBy     string
	Granularity string
	Period      string
	From        string
	To          string
	Months      int
}

func (q CostExploreQuery) values() url.Values {
	v := url.Values{}
	for k, s := range map[string]string{"group_by": q.GroupBy, "granularity": q.Granularity, "period": q.Period, "from": q.From, "to": q.To} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if q.Months > 0 {
		v.Set("months", strconv.Itoa(q.Months))
	}
	return v
}

// ExploreCosts calls GET /api/v1/costs/explore.
func (c *Client) ExploreCosts(ctx context.Context, q CostExploreQuery) (CostExploration, error) {
	path := "/api/v1/costs/explore"
	if v := q.values(); len(v) > 0 {
		path += "?" + v.Encode()
	}
	return getJSON[CostExploration](ctx, c, path)
}

// CostBudgetStatus is one named budget with its month to date position.
type CostBudgetStatus struct {
	costbudget.Budget
	Currency         string         `json:"currency"`
	Period           string         `json:"period"`
	Spent            float64        `json:"spent"`
	Pct              float64        `json:"pct"`
	Forecast         usagecost.Band `json:"forecast"`
	ForecastPct      float64        `json:"forecast_pct"`
	Highest          int            `json:"highest"`
	Enforced         string         `json:"enforced"`
	Apps             []string       `json:"apps"`
	Level            string         `json:"level"`
	SuggestedMonthly float64        `json:"suggested_monthly"`
	ResetsAt         time.Time      `json:"resets_at"`
}

// CostBudgets is GET /api/v1/costs/budgets.
type CostBudgets struct {
	Budgets  []CostBudgetStatus `json:"budgets"`
	Currency string             `json:"currency"`
}

// ListCostBudgets calls GET /api/v1/costs/budgets.
func (c *Client) ListCostBudgets(ctx context.Context) (CostBudgets, error) {
	return getJSON[CostBudgets](ctx, c, "/api/v1/costs/budgets")
}

// CreateCostBudget calls POST /api/v1/costs/budgets.
func (c *Client) CreateCostBudget(ctx context.Context, body map[string]any) (costbudget.Budget, error) {
	var out costbudget.Budget
	err := c.do(ctx, http.MethodPost, "/api/v1/costs/budgets", body, &out)
	return out, err
}

// UpdateCostBudget calls PUT /api/v1/costs/budgets/{id}; only the keys in body change.
func (c *Client) UpdateCostBudget(ctx context.Context, id string, body map[string]any) (costbudget.Budget, error) {
	var out costbudget.Budget
	err := c.do(ctx, http.MethodPut, "/api/v1/costs/budgets/"+PathEscape(id), body, &out)
	return out, err
}

// DeleteCostBudget calls DELETE /api/v1/costs/budgets/{id}.
func (c *Client) DeleteCostBudget(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/costs/budgets/"+PathEscape(id))
}

// CostExport is GET /api/v1/costs/export: flat chargeback rows.
type CostExport struct {
	Rows       []usagecost.ExportRow `json:"rows"`
	Currency   string                `json:"currency"`
	Configured bool                  `json:"configured"`
}

// ExportCosts calls GET /api/v1/costs/export.
func (c *Client) ExportCosts(ctx context.Context, q CostExploreQuery) (CostExport, error) {
	path := "/api/v1/costs/export"
	if v := q.values(); len(v) > 0 {
		path += "?" + v.Encode()
	}
	return getJSON[CostExport](ctx, c, path)
}

// CostAnomalies is GET /api/v1/costs/anomalies.
type CostAnomalies struct {
	Anomalies    []costbudget.Anomaly `json:"anomalies"`
	Currency     string               `json:"currency"`
	Multiplier   float64              `json:"multiplier"`
	MinAmount    float64              `json:"min_amount"`
	BaselineDays int                  `json:"baseline_days"`
	Days         int                  `json:"days"`
}

// ListCostAnomalies calls GET /api/v1/costs/anomalies; days 0 uses the server default.
func (c *Client) ListCostAnomalies(ctx context.Context, days int) (CostAnomalies, error) {
	path := "/api/v1/costs/anomalies"
	if days > 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	return getJSON[CostAnomalies](ctx, c, path)
}
