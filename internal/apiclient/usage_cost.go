package apiclient

import (
	"context"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/usagecost"
)

// UsageReport is GET /api/v1/usage/report.
type UsageReport struct {
	usagecost.Report
	Currency            string            `json:"currency"`
	Mode                string            `json:"mode"`
	Basis               string            `json:"basis"`
	Labels              map[string]string `json:"labels"`
	UnpricedNodes       []string          `json:"unpriced_nodes"`
	IncludesUnallocated bool              `json:"includes_unallocated"`
	Configured          bool              `json:"configured"`
	TelemetryAvailable  bool              `json:"telemetry_available"`
	GeneratedAt         string            `json:"generated_at"`
}

// UsageNodeInfo is one node's bill and capacity in UsageSettings.
type UsageNodeInfo struct {
	NodeID         string  `json:"node_id"`
	Name           string  `json:"name"`
	MonthlyPrice   float64 `json:"monthly_price"`
	VCPUs          float64 `json:"vcpus"`
	MemoryGiB      float64 `json:"memory_gib"`
	DetectedVCPUs  float64 `json:"detected_vcpus"`
	DetectedMemGiB float64 `json:"detected_memory_gib"`
	Priced         bool    `json:"priced"`
}

// UsageSettings is GET/PUT /api/v1/usage/settings.
type UsageSettings struct {
	Settings usagecost.Settings `json:"settings"`
	Nodes    []UsageNodeInfo    `json:"nodes"`
	Note     string             `json:"note"`
}

// UsageSettingsUpdate is the PUT body; nil fields are left unchanged.
type UsageSettingsUpdate struct {
	Settings     *usagecost.Settings    `json:"settings,omitempty"`
	Nodes        *[]usagecost.NodePrice `json:"nodes,omitempty"`
	RepriceMonth bool                   `json:"reprice_month,omitempty"`
}

// UsageBudgets is GET /api/v1/usage/budgets.
type UsageBudgets struct {
	Budgets  []usagecost.BudgetStatus `json:"budgets"`
	Currency string                   `json:"currency"`
}

// UsageReportQuery selects the period of a report.
type UsageReportQuery struct {
	Period string
	From   string
	To     string
}

func (q UsageReportQuery) values() url.Values {
	v := url.Values{}
	if q.Period != "" {
		v.Set("period", q.Period)
	}
	if q.From != "" {
		v.Set("from", q.From)
	}
	if q.To != "" {
		v.Set("to", q.To)
	}
	return v
}

// GetUsageReport calls GET /api/v1/usage/report.
func (c *Client) GetUsageReport(ctx context.Context, q UsageReportQuery) (UsageReport, error) {
	path := "/api/v1/usage/report"
	if v := q.values(); len(v) > 0 {
		path += "?" + v.Encode()
	}
	return getJSON[UsageReport](ctx, c, path)
}

// DownloadUsageReportCSV calls GET /api/v1/usage/report?format=csv.
func (c *Client) DownloadUsageReportCSV(ctx context.Context, q UsageReportQuery) ([]byte, error) {
	v := q.values()
	v.Set("format", "csv")
	return c.downloadRaw(ctx, "/api/v1/usage/report?"+v.Encode())
}

// GetUsageSettings calls GET /api/v1/usage/settings.
func (c *Client) GetUsageSettings(ctx context.Context) (UsageSettings, error) {
	return getJSON[UsageSettings](ctx, c, "/api/v1/usage/settings")
}

// UpdateUsageSettings calls PUT /api/v1/usage/settings.
func (c *Client) UpdateUsageSettings(ctx context.Context, u UsageSettingsUpdate) (UsageSettings, error) {
	var out UsageSettings
	err := c.do(ctx, http.MethodPut, "/api/v1/usage/settings", u, &out)
	return out, err
}

// ListUsageBudgets calls GET /api/v1/usage/budgets.
func (c *Client) ListUsageBudgets(ctx context.Context) (UsageBudgets, error) {
	return getJSON[UsageBudgets](ctx, c, "/api/v1/usage/budgets")
}

// SetUsageBudget calls PUT /api/v1/usage/budgets.
func (c *Client) SetUsageBudget(ctx context.Context, scope, scopeID string, monthly, warnPct float64) (usagecost.Budget, error) {
	body := map[string]any{"scope": scope, "scope_id": scopeID, "monthly": monthly}
	if warnPct > 0 {
		body["warn_pct"] = warnPct
	}
	var out usagecost.Budget
	err := c.do(ctx, http.MethodPut, "/api/v1/usage/budgets", body, &out)
	return out, err
}

// DeleteUsageBudget calls DELETE /api/v1/usage/budgets/{id}.
func (c *Client) DeleteUsageBudget(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/usage/budgets/"+PathEscape(id))
}

// CostMonthly is GET /api/v1/costs/monthly.
type CostMonthly struct {
	Month    string  `json:"month"`
	Currency string  `json:"currency"`
	Total    float64 `json:"total"`
	Projects []struct {
		ProjectID string  `json:"project_id"`
		Project   string  `json:"project"`
		Total     float64 `json:"total"`
		Apps      []struct {
			Kind  string  `json:"kind"`
			Name  string  `json:"name"`
			Total float64 `json:"total"`
		} `json:"apps"`
	} `json:"projects"`
}

// GetCostMonthly calls GET /api/v1/costs/monthly.
func (c *Client) GetCostMonthly(ctx context.Context, month string) (CostMonthly, error) {
	path := "/api/v1/costs/monthly"
	return getJSON[CostMonthly](ctx, c, path+monthQuery(month, false))
}

// DownloadCostMonthlyCSV calls GET /api/v1/costs/monthly?format=csv.
func (c *Client) DownloadCostMonthlyCSV(ctx context.Context, month string) ([]byte, error) {
	return c.downloadRaw(ctx, "/api/v1/costs/monthly"+monthQuery(month, true))
}

func monthQuery(month string, csv bool) string {
	v := url.Values{}
	if month != "" {
		v.Set("month", month)
	}
	if csv {
		v.Set("format", "csv")
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}
