package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// AppScrapeTargetResource is GET/PUT /api/v1/apps/{name}/scrape-target.
type AppScrapeTargetResource struct {
	Configured bool   `json:"configured"`
	Port       int    `json:"port"`
	Path       string `json:"path"`
	LastError  string `json:"last_error,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// AppScrapedPoint is one stored sample of a scraped series.
type AppScrapedPoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// AppScrapedSeries is one label set of a scraped metric.
type AppScrapedSeries struct {
	Labels string            `json:"labels"`
	Points []AppScrapedPoint `json:"points"`
}

// AppScrapedMetricsResource is GET /api/v1/apps/{name}/scraped-metrics.
type AppScrapedMetricsResource struct {
	Names  []string           `json:"names,omitempty"`
	Metric string             `json:"metric,omitempty"`
	Series []AppScrapedSeries `json:"series,omitempty"`
}

// GetAppScrapeTarget reads where an app's own metrics are scraped from.
func (c *Client) GetAppScrapeTarget(ctx context.Context, name string) (AppScrapeTargetResource, error) {
	return getJSON[AppScrapeTargetResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/scrape-target")
}

// SetAppScrapeTarget sets the container port and path the control plane scrapes.
func (c *Client) SetAppScrapeTarget(ctx context.Context, name string, port int, path string) (AppScrapeTargetResource, error) {
	var out AppScrapeTargetResource
	body := map[string]any{"port": port, "path": path}
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+PathEscape(name)+"/scrape-target", body, &out)
	return out, err
}

// DeleteAppScrapeTarget stops scraping an app.
func (c *Client) DeleteAppScrapeTarget(ctx context.Context, name string) error {
	return c.del(ctx, "/api/v1/apps/"+PathEscape(name)+"/scrape-target")
}

// QueryAppScrapedMetrics lists scraped names when metric is empty, else one metric's series.
func (c *Client) QueryAppScrapedMetrics(ctx context.Context, name, metric string, from, to time.Time) (AppScrapedMetricsResource, error) {
	q := url.Values{}
	if metric != "" {
		q.Set("metric", metric)
		q.Set("from", from.UTC().Format(time.RFC3339))
		q.Set("to", to.UTC().Format(time.RFC3339))
	}
	path := "/api/v1/apps/" + PathEscape(name) + "/scraped-metrics"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[AppScrapedMetricsResource](ctx, c, path)
}

// AppScrapeDetection is POST /api/v1/apps/{name}/scrape-target/detect.
type AppScrapeDetection struct {
	Found  bool   `json:"found"`
	Port   int    `json:"port,omitempty"`
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason,omitempty"`
	Tried  []int  `json:"tried"`
}

// DetectAppScrapeTarget probes the app's container for /metrics and saves the first that parses.
func (c *Client) DetectAppScrapeTarget(ctx context.Context, name string) (AppScrapeDetection, error) {
	var out AppScrapeDetection
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/scrape-target/detect", nil, &out)
	return out, err
}
