package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// AppSleepOverviewItem is one row of GET /api/v1/apps/sleep/overview.
type AppSleepOverviewItem struct {
	Name                string     `json:"name"`
	Enabled             bool       `json:"enabled"`
	Sleeping            bool       `json:"sleeping"`
	Eligible            bool       `json:"eligible"`
	IdleMinutes         int        `json:"idle_minutes"`
	Since               *time.Time `json:"since,omitempty"`
	WillSleepAt         *time.Time `json:"will_sleep_at,omitempty"`
	BlockerCodes        []string   `json:"blocker_codes"`
	MeasuredMemoryBytes *int64     `json:"measured_memory_bytes"`
}

// AppSleepOverview is GET /api/v1/apps/sleep/overview.
type AppSleepOverview struct {
	Enabled  int                    `json:"enabled"`
	Sleeping int                    `json:"sleeping"`
	Eligible int                    `json:"eligible"`
	Apps     []AppSleepOverviewItem `json:"apps"`
}

// GetAppsSleepOverview calls GET /api/v1/apps/sleep/overview.
func (c *Client) GetAppsSleepOverview(ctx context.Context) (AppSleepOverview, error) {
	// ref: 18098c6e24a1
	return getJSON[AppSleepOverview](ctx, c, "/api/v1/apps/sleep/overview")
}

// GitSourceSummary is one row of GET /api/v1/apps/git-sources.
type GitSourceSummary struct {
	ServiceName string `json:"service_name"`
	RepoURL     string `json:"repo_url"`
	Branch      string `json:"branch"`
}

// ListGitSourceSummaries calls GET /api/v1/apps/git-sources.
func (c *Client) ListGitSourceSummaries(ctx context.Context) ([]GitSourceSummary, error) {
	return getJSON[[]GitSourceSummary](ctx, c, "/api/v1/apps/git-sources")
}

// SearchAppAccessLog calls GET /api/v1/apps/{name}/access/search with the same filters as SearchAccessLog.
func (c *Client) SearchAppAccessLog(ctx context.Context, app string, filters url.Values) (AccessSearchResource, error) {
	return getJSON[AccessSearchResource](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/access/search?"+filters.Encode())
}

// AbortRollout calls POST /api/v1/apps/{name}/rollout/abort; the result is the rollback it started.
func (c *Client) AbortRollout(ctx context.Context, appName string) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(appName)+"/rollout/abort", nil, &out)
	return out, err
}
