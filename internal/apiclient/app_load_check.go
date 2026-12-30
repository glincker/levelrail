package apiclient

import (
	"context"
	"net/http"
	"time"
)

// AppLoadCheckRequest starts a capacity check; Domain must be one of the app's own.
type AppLoadCheckRequest struct {
	Domain  string `json:"domain,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
}

// AppLoadCheckResult is what a finished run saw.
type AppLoadCheckResult struct {
	Reason      string  `json:"reason"`
	Sent        int     `json:"sent"`
	OK          int     `json:"ok"`
	ClientError int     `json:"client_errors"`
	Redirects   int     `json:"redirects"`
	Failed      int     `json:"failed"`
	P50MS       int64   `json:"p50_ms"`
	P95MS       int64   `json:"p95_ms"`
	MaxMS       int64   `json:"max_ms"`
	Seconds     float64 `json:"seconds"`
	Sentence    string  `json:"sentence"`
}

// AppLoadCheck is the app's latest run; State is none, running or finished.
type AppLoadCheck struct {
	State           string              `json:"state"`
	ID              string              `json:"id,omitempty"`
	URL             string              `json:"url,omitempty"`
	StartedAt       *time.Time          `json:"started_at,omitempty"`
	RatePerSecond   int                 `json:"rate_per_second"`
	Concurrency     int                 `json:"concurrency"`
	DurationSeconds int                 `json:"duration_seconds"`
	Result          *AppLoadCheckResult `json:"result,omitempty"`
}

func appLoadCheckPath(app string) string { return "/api/v1/apps/" + PathEscape(app) + "/load-check" }

// StartAppLoadCheck calls POST /api/v1/apps/{name}/load-check.
func (c *Client) StartAppLoadCheck(ctx context.Context, app string, req AppLoadCheckRequest) (AppLoadCheck, error) {
	// ref: cf29940ecdd0
	var out AppLoadCheck
	err := c.do(ctx, http.MethodPost, appLoadCheckPath(app), req, &out)
	return out, err
}

// AppLoadCheck calls GET /api/v1/apps/{name}/load-check.
func (c *Client) AppLoadCheck(ctx context.Context, app string) (AppLoadCheck, error) {
	return getJSON[AppLoadCheck](ctx, c, appLoadCheckPath(app))
}

// CancelAppLoadCheck calls POST /api/v1/apps/{name}/load-check/cancel.
func (c *Client) CancelAppLoadCheck(ctx context.Context, app string) error {
	return c.do(ctx, http.MethodPost, appLoadCheckPath(app)+"/cancel", nil, nil)
}
