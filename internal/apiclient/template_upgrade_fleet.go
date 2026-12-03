package apiclient

import (
	"context"
	"net/http"
)

// TemplateUpgradeFleetItem mirrors one row of GET /api/v1/template-upgrades.
type TemplateUpgradeFleetItem struct {
	AppID        string `json:"app_id"`
	TemplateID   string `json:"template_id"`
	FromVersion  string `json:"from_version"`
	ToVersion    string `json:"to_version"`
	Risk         string `json:"risk"`
	Automatic    bool   `json:"automatic"`
	BulkEligible bool   `json:"bulk_eligible"`
}

// TemplateUpgradeFleet mirrors the GET /api/v1/template-upgrades body.
type TemplateUpgradeFleet struct {
	Apps []TemplateUpgradeFleetItem `json:"apps"`
	// RecentRuns holds the latest upgrade run of each app.
	RecentRuns []TemplateUpgradeRun `json:"recent_runs,omitempty"`
}

// TemplateUpgradeBulkRequest is the POST /api/v1/template-upgrades/bulk body. DryRun is a
// pointer so the client always states the mode instead of leaning on the server default.
type TemplateUpgradeBulkRequest struct {
	Apps         []string `json:"apps,omitempty"`
	DryRun       *bool    `json:"dry_run,omitempty"`
	ConfirmToken string   `json:"confirm_token,omitempty"`
}

// TemplateUpgradeBulkResult is one app of a bulk run.
type TemplateUpgradeBulkResult struct {
	AppID       string `json:"app_id"`
	FromVersion string `json:"from_version,omitempty"`
	ToVersion   string `json:"to_version,omitempty"`
	Risk        string `json:"risk,omitempty"`
	Status      string `json:"status"`
	Code        string `json:"code,omitempty"`
	Message     string `json:"message,omitempty"`
}

// TemplateUpgradeBulkResponse mirrors the bulk route answer.
type TemplateUpgradeBulkResponse struct {
	DryRun       bool                        `json:"dry_run"`
	ConfirmToken string                      `json:"confirm_token,omitempty"`
	MaxApps      int                         `json:"max_apps"`
	Results      []TemplateUpgradeBulkResult `json:"results"`
}

// ListTemplateUpgrades calls GET /api/v1/template-upgrades.
func (c *Client) ListTemplateUpgrades(ctx context.Context) (TemplateUpgradeFleet, error) {
	return getJSON[TemplateUpgradeFleet](ctx, c, "/api/v1/template-upgrades")
}

// BulkTemplateUpgrade calls POST /api/v1/template-upgrades/bulk.
func (c *Client) BulkTemplateUpgrade(ctx context.Context, req TemplateUpgradeBulkRequest) (TemplateUpgradeBulkResponse, error) {
	var out TemplateUpgradeBulkResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/template-upgrades/bulk", req, &out)
	return out, err
}
