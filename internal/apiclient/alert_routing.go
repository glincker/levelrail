package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// AlertRoute mirrors internal/api's alertRouteResource.
type AlertRoute struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Position  int    `json:"position"`
	Enabled   bool   `json:"enabled"`
	Default   bool   `json:"default"`
	Continue  bool   `json:"continue"`
	App       string `json:"app,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
	TeamID    string `json:"team_id,omitempty"`
	Severity  string `json:"severity,omitempty"`
	Kind      string `json:"kind,omitempty"`
	ChannelID string `json:"channel_id"`
}

// AlertRoutePreviewEntry is one route outcome in a preview.
type AlertRoutePreviewEntry struct {
	RouteID     string `json:"route_id"`
	RouteName   string `json:"route_name"`
	ChannelID   string `json:"channel_id"`
	ChannelName string `json:"channel_name,omitempty"`
	Reason      string `json:"reason"`
}

// AlertRoutePreview answers who would receive an alert.
type AlertRoutePreview struct {
	Deliver   []AlertRoutePreviewEntry `json:"deliver"`
	Skipped   []AlertRoutePreviewEntry `json:"skipped"`
	InboxOnly bool                     `json:"inbox_only"`
}

// ListAlertRoutes calls GET /api/v1/alert-routes.
func (c *Client) ListAlertRoutes(ctx context.Context) ([]AlertRoute, error) {
	// ref: 06c4e580f0df
	return getJSON[[]AlertRoute](ctx, c, "/api/v1/alert-routes")
}

// CreateAlertRoute calls POST /api/v1/alert-routes.
func (c *Client) CreateAlertRoute(ctx context.Context, r AlertRoute) (AlertRoute, error) {
	var out AlertRoute
	err := c.do(ctx, http.MethodPost, "/api/v1/alert-routes", r, &out)
	return out, err
}

// UpdateAlertRoute calls PUT /api/v1/alert-routes/{id}.
func (c *Client) UpdateAlertRoute(ctx context.Context, id string, r AlertRoute) (AlertRoute, error) {
	var out AlertRoute
	err := c.do(ctx, http.MethodPut, "/api/v1/alert-routes/"+url.PathEscape(id), r, &out)
	return out, err
}

// DeleteAlertRoute calls DELETE /api/v1/alert-routes/{id}.
func (c *Client) DeleteAlertRoute(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/alert-routes/"+url.PathEscape(id), nil, nil)
}

// PreviewAlertRoutes calls GET /api/v1/alert-routes/preview.
func (c *Client) PreviewAlertRoutes(ctx context.Context, app, severity, kind, ruleChannelID string) (AlertRoutePreview, error) {
	q := url.Values{}
	for k, v := range map[string]string{"app": app, "severity": severity, "kind": kind, "rule_channel_id": ruleChannelID} {
		if v != "" {
			q.Set(k, v)
		}
	}
	path := "/api/v1/alert-routes/preview"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[AlertRoutePreview](ctx, c, path)
}
