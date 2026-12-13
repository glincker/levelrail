package apiclient

import (
	"context"
	"net/http"
)

// AppStatusPage is one app's public status page setting.
type AppStatusPage struct {
	App         string `json:"app"`
	Enabled     bool   `json:"enabled"`
	Title       string `json:"title"`
	PageEnabled bool   `json:"page_enabled"`
	PublicPath  string `json:"public_path"`
}

// GetAppStatusPage calls GET /api/v1/apps/{name}/status-page.
func (c *Client) GetAppStatusPage(ctx context.Context, app string) (AppStatusPage, error) {
	// ref: 8cb52486cf25
	return getJSON[AppStatusPage](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/status-page")
}

// SetAppStatusPage calls PUT /api/v1/apps/{name}/status-page.
func (c *Client) SetAppStatusPage(ctx context.Context, app string, enabled bool, title string) (AppStatusPage, error) {
	var out AppStatusPage
	body := map[string]any{"enabled": enabled, "title": title}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(app)+"/status-page", body, &out)
	return out, err
}
