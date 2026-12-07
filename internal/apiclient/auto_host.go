package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AutoHost is an app's automatic hostname setting.
type AutoHost struct {
	Enabled  bool   `json:"enabled"`
	Hostname string `json:"hostname,omitempty"`
}

// CertBudget is the certificates issued in the last week against the warning level.
type CertBudget struct {
	Issued     int       `json:"issued"`
	Warn       int       `json:"warn"`
	WindowDays int       `json:"window_days"`
	Over       bool      `json:"over"`
	CheckedAt  time.Time `json:"checked_at"`
}

// GetAutoHost calls GET /api/v1/apps/{name}/auto-host.
func (c *Client) GetAutoHost(ctx context.Context, app string) (AutoHost, error) {
	return getJSON[AutoHost](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/auto-host")
}

// SetAutoHost calls PUT /api/v1/apps/{name}/auto-host.
func (c *Client) SetAutoHost(ctx context.Context, app string, enabled bool) (AutoHost, error) {
	var out AutoHost
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(app)+"/auto-host", map[string]bool{"enabled": enabled}, &out)
	return out, err
}

// GetCertBudget calls GET /api/v1/certificates/budget.
func (c *Client) GetCertBudget(ctx context.Context) (CertBudget, error) {
	return getJSON[CertBudget](ctx, c, "/api/v1/certificates/budget")
}

// CTWatchFinding is a logged certificate this server did not issue.
type CTWatchFinding struct {
	Domain    string    `json:"domain"`
	Serial    string    `json:"serial"`
	Issuer    string    `json:"issuer,omitempty"`
	App       string    `json:"app,omitempty"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
}

// CTWatchStatus is the Certificate Transparency watch state.
type CTWatchStatus struct {
	Enabled   bool             `json:"enabled"`
	Interval  string           `json:"interval"`
	LastRun   *time.Time       `json:"last_run,omitempty"`
	LastError string           `json:"last_error,omitempty"`
	Checked   int              `json:"checked"`
	Findings  []CTWatchFinding `json:"findings"`
}

// GetCTWatch calls GET /api/v1/certificates/ct-watch.
func (c *Client) GetCTWatch(ctx context.Context) (CTWatchStatus, error) {
	return getJSON[CTWatchStatus](ctx, c, "/api/v1/certificates/ct-watch")
}

// RunCTWatch calls POST /api/v1/certificates/ct-watch/run.
func (c *Client) RunCTWatch(ctx context.Context) (CTWatchStatus, error) {
	var out CTWatchStatus
	err := c.do(ctx, http.MethodPost, "/api/v1/certificates/ct-watch/run", nil, &out)
	return out, err
}
