package apiclient

import (
	"context"
	"net/http"
)

// TelemetrySource is the stored volume of one telemetry source.
type TelemetrySource struct {
	Source            string `json:"source"`
	Bytes             int64  `json:"bytes"`
	Rows              int64  `json:"rows"`
	Trimmable         bool   `json:"trimmable"`
	GrowthBytesPerDay int64  `json:"growth_bytes_per_day"`
}

// TelemetryStorage is GET /api/v1/system/telemetry/storage.
type TelemetryStorage struct {
	BudgetBytes    int64             `json:"budget_bytes"`
	BudgetAuto     bool              `json:"budget_auto"`
	Enforce        bool              `json:"enforce"`
	FloorBytes     int64             `json:"floor_bytes"`
	LiveBytes      int64             `json:"live_bytes"`
	FileBytes      int64             `json:"file_bytes"`
	FreeBytes      int64             `json:"free_bytes"`
	DiskTotalBytes int64             `json:"disk_total_bytes"`
	OverBudget     bool              `json:"over_budget"`
	DaysUntilFull  *float64          `json:"days_until_full"`
	Shrinks        bool              `json:"shrinks"`
	Estimated      bool              `json:"estimated"`
	Sources        []TelemetrySource `json:"sources"`
}

// TelemetryCut is what one source loses, or lost, to the budget.
type TelemetryCut struct {
	Source string   `json:"source"`
	Rows   int64    `json:"rows"`
	Bytes  int64    `json:"bytes"`
	Until  string   `json:"until,omitempty"`
	Apps   []string `json:"apps"`
}

// TelemetryPreview is POST /api/v1/system/telemetry/storage/preview.
type TelemetryPreview struct {
	BudgetBytes int64          `json:"budget_bytes"`
	LiveBytes   int64          `json:"live_bytes"`
	TargetBytes int64          `json:"target_bytes"`
	NeedBytes   int64          `json:"need_bytes"`
	UnmetBytes  int64          `json:"unmet_bytes"`
	OverBudget  bool           `json:"over_budget"`
	Enforce     bool           `json:"enforce"`
	Cuts        []TelemetryCut `json:"cuts"`
}

// TelemetryReclaim is POST /api/v1/system/telemetry/storage/reclaim.
type TelemetryReclaim struct {
	BeforeBytes int64          `json:"before_bytes"`
	AfterBytes  int64          `json:"after_bytes"`
	Done        bool           `json:"done"`
	UnmetBytes  int64          `json:"unmet_bytes"`
	Deleted     []TelemetryCut `json:"deleted"`
}

const telemetryStoragePath = "/api/v1/system/telemetry/storage"

// GetTelemetryStorage returns usage per source against the total budget.
func (c *Client) GetTelemetryStorage(ctx context.Context) (TelemetryStorage, error) {
	// ref: 1de982fc13f6
	return getJSON[TelemetryStorage](ctx, c, telemetryStoragePath)
}

// PreviewTelemetryStorage lists what the budget would trim; budgetMB nil uses the saved budget.
func (c *Client) PreviewTelemetryStorage(ctx context.Context, budgetMB *int) (TelemetryPreview, error) {
	var out TelemetryPreview
	body := map[string]int{}
	if budgetMB != nil {
		body["budget_mb"] = *budgetMB
	}
	err := c.do(ctx, http.MethodPost, telemetryStoragePath+"/preview", body, &out)
	return out, err
}

// ReclaimTelemetryStorage runs one bounded trim pass.
func (c *Client) ReclaimTelemetryStorage(ctx context.Context) (TelemetryReclaim, error) {
	var out TelemetryReclaim
	err := c.do(ctx, http.MethodPost, telemetryStoragePath+"/reclaim", nil, &out)
	return out, err
}
