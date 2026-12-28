package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AlertLogSelector narrows a log rule that watches more than one app.
type AlertLogSelector struct {
	Apps    []string `json:"apps,omitempty"`
	Project string   `json:"project,omitempty"`
	Tag     string   `json:"tag,omitempty"`
	Servers []string `json:"servers,omitempty"`
	Devices []string `json:"devices,omitempty"`
}

// LogAlertPreviewSource is one stream's share of a preview.
type LogAlertPreviewSource struct {
	Source  string `json:"source"`
	Lines   int    `json:"lines"`
	Matched int    `json:"matched"`
}

// LogAlertPreview is what a rule would have done over the last day.
type LogAlertPreview struct {
	From    time.Time               `json:"from"`
	To      time.Time               `json:"to"`
	Matched int                     `json:"matched"`
	Fires   int                     `json:"fires"`
	Sources []LogAlertPreviewSource `json:"sources"`
	Silent  []string                `json:"silent"`
	Samples []string                `json:"samples"`
	Partial bool                    `json:"partial"`
}

// ListLogAlerts calls GET /api/v1/log-alerts.
func (c *Client) ListLogAlerts(ctx context.Context) ([]AlertRuleResource, error) {
	// ref: b04044579111
	return getJSON[[]AlertRuleResource](ctx, c, "/api/v1/log-alerts")
}

// CreateLogAlert calls POST /api/v1/log-alerts.
func (c *Client) CreateLogAlert(ctx context.Context, req CreateAlertRuleRequest) (AlertRuleResource, error) {
	var out AlertRuleResource
	err := c.do(ctx, http.MethodPost, "/api/v1/log-alerts", req, &out)
	return out, err
}

// PreviewLogAlert calls POST /api/v1/log-alerts/preview.
func (c *Client) PreviewLogAlert(ctx context.Context, req CreateAlertRuleRequest) (LogAlertPreview, error) {
	var out LogAlertPreview
	err := c.do(ctx, http.MethodPost, "/api/v1/log-alerts/preview", req, &out)
	return out, err
}

// DeleteLogAlert calls DELETE /api/v1/log-alerts/{id}.
func (c *Client) DeleteLogAlert(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/log-alerts/"+PathEscape(id), nil, nil)
}
