package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// EnvironmentSettingsItem is one setting that differs between two paired apps.
type EnvironmentSettingsItem struct {
	Field string `json:"field"`
	Group string `json:"group"`
	A     string `json:"a"`
	B     string `json:"b"`
}

// EnvironmentHealthCopy is the plan to copy one app's health check onto its pair.
type EnvironmentHealthCopy struct {
	SourceApp      string          `json:"source_app"`
	TargetApp      string          `json:"target_app"`
	Allowed        bool            `json:"allowed"`
	ReasonCode     string          `json:"reason_code,omitempty"`
	Reason         string          `json:"reason,omitempty"`
	Before         json.RawMessage `json:"before"`
	After          json.RawMessage `json:"after"`
	TargetRevision string          `json:"target_revision"`
	Plan           string          `json:"plan"`
	PortDiffers    bool            `json:"port_differs"`
}

// EnvironmentSettingsDiffApp is one app, or app pair, of a settings diff.
type EnvironmentSettingsDiffApp struct {
	Key        string                    `json:"key"`
	AppA       string                    `json:"app_a,omitempty"`
	AppB       string                    `json:"app_b,omitempty"`
	Status     string                    `json:"status"`
	Items      []EnvironmentSettingsItem `json:"items"`
	HealthCopy *EnvironmentHealthCopy    `json:"health_copy,omitempty"`
}

// EnvironmentSettingsDiff is GET .../environments/settings-diff.
type EnvironmentSettingsDiff struct {
	ProjectID string `json:"project_id"`
	A         struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"a"`
	B struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"b"`
	Apps []EnvironmentSettingsDiffApp `json:"apps"`
	Look int                          `json:"look"`
}

// GetEnvironmentSettingsDiff compares app settings between environments a and b of a project.
func (c *Client) GetEnvironmentSettingsDiff(ctx context.Context, project, a, b string) (EnvironmentSettingsDiff, error) {
	// ref: f1744d8b39e4
	q := url.Values{"a": {a}, "b": {b}}
	return getJSON[EnvironmentSettingsDiff](ctx, c, "/api/v1/projects/"+PathEscape(project)+"/environments/settings-diff?"+q.Encode())
}

// CopyAppHealth writes a planned health check, failing with 409 when the target changed since the plan.
func (c *Client) CopyAppHealth(ctx context.Context, plan EnvironmentHealthCopy) error {
	var out AppHealthResource
	return c.do(WithIfMatch(ctx, plan.TargetRevision), http.MethodPut,
		"/api/v1/apps/"+PathEscape(plan.TargetApp)+"/health", plan.After, &out)
}
