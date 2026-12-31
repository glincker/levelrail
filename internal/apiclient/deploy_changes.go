package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// SlowRoute is one route that answers slower after a deploy.
type SlowRoute struct {
	Route          string  `json:"route"`
	BeforeRequests int64   `json:"before_requests"`
	AfterRequests  int64   `json:"after_requests"`
	BeforeAvgMs    float64 `json:"before_avg_ms"`
	AfterAvgMs     float64 `json:"after_avg_ms"`
	SlowerPercent  float64 `json:"slower_percent"`
}

// SlowRoutes compares route latency before and after one deploy.
type SlowRoutes struct {
	DeployID    string      `json:"deploy_id"`
	State       string      `json:"state"`
	BeforeFrom  *string     `json:"before_from"`
	BeforeTo    *string     `json:"before_to"`
	AfterFrom   *string     `json:"after_from"`
	AfterTo     *string     `json:"after_to"`
	MinRequests int         `json:"min_requests"`
	Compared    int         `json:"compared"`
	TooFew      int         `json:"too_few"`
	Routes      []SlowRoute `json:"routes"`
}

// ContractSide is the API document read after one deploy.
type ContractSide struct {
	DeployID   string  `json:"deploy_id"`
	State      string  `json:"state"`
	Message    string  `json:"message,omitempty"`
	Source     string  `json:"source,omitempty"`
	CapturedAt *string `json:"captured_at"`
	Operations int     `json:"operations"`
}

// APIChange is one difference between two API documents.
type APIChange struct {
	Kind     string `json:"kind"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Detail   string `json:"detail,omitempty"`
	Breaking bool   `json:"breaking"`
}

// APIChanges compares the API documents of two deploys.
type APIChanges struct {
	State     string        `json:"state"`
	From      *ContractSide `json:"from"`
	To        *ContractSide `json:"to"`
	Breaking  int           `json:"breaking"`
	Changes   []APIChange   `json:"changes"`
	Truncated bool          `json:"truncated"`
}

// PageInsecureRef is an http address named by an https page.
type PageInsecureRef struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

// PageAsset is one of the app's own files the start page loads.
type PageAsset struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	Bytes     int64  `json:"bytes"`
	Measured  bool   `json:"measured"`
	Truncated bool   `json:"truncated,omitempty"`
}

// PageReport is what a start page check found.
type PageReport struct {
	State         string            `json:"state"`
	Message       string            `json:"message,omitempty"`
	Status        int               `json:"status"`
	HTTPSPage     bool              `json:"https_page"`
	Insecure      []PageInsecureRef `json:"insecure"`
	InsecureCount int               `json:"insecure_count"`
	HTMLBytes     int64             `json:"html_bytes"`
	TotalBytes    int64             `json:"total_bytes"`
	Assets        []PageAsset       `json:"assets"`
	External      int               `json:"external_not_measured"`
	Skipped       int               `json:"skipped"`
	Truncated     bool              `json:"truncated"`
}

// PageCheck is the start page check of one deploy.
type PageCheck struct {
	DeployID  string      `json:"deploy_id"`
	State     string      `json:"state"`
	CheckedAt *string     `json:"checked_at"`
	Page      *PageReport `json:"page"`
}

// QueueHistoryPoint is one bucket; a nil number is a gap, never zero.
type QueueHistoryPoint struct {
	At                   string `json:"at"`
	Waiting              *int64 `json:"waiting"`
	Active               *int64 `json:"active"`
	Failed               *int64 `json:"failed"`
	OldestWaitingSeconds *int64 `json:"oldest_waiting_seconds"`
}

// QueueHistory is one queue's depth and age over time.
type QueueHistory struct {
	Database      string              `json:"database"`
	Queue         string              `json:"queue"`
	Prefix        string              `json:"prefix"`
	From          string              `json:"from"`
	To            string              `json:"to"`
	BucketSeconds int                 `json:"bucket_seconds"`
	Points        []QueueHistoryPoint `json:"points"`
}

func appPath(app string) string { return "/api/v1/apps/" + PathEscape(app) }

// DeploySlowRoutes calls GET /api/v1/apps/{name}/deploys/{deployId}/slow-routes.
func (c *Client) DeploySlowRoutes(ctx context.Context, app, deploy string) (SlowRoutes, error) {
	// ref: 640891810f10
	return getJSON[SlowRoutes](ctx, c, appPath(app)+"/deploys/"+PathEscape(deploy)+"/slow-routes")
}

// APIChanges calls GET /api/v1/apps/{name}/api-changes. from and to may be empty.
func (c *Client) APIChanges(ctx context.Context, app, from, to string) (APIChanges, error) {
	q := url.Values{}
	if from != "" {
		q.Set("from", from)
	}
	if to != "" {
		q.Set("to", to)
	}
	path := appPath(app) + "/api-changes"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[APIChanges](ctx, c, path)
}

// APIOperation is one method on one path. Required holds "query:name",
// "header:name", "cookie:name", "body" and "body:field".
type APIOperation struct {
	Method    string   `json:"method"`
	Path      string   `json:"path"`
	Required  []string `json:"required,omitempty"`
	Responses []string `json:"responses,omitempty"`
}

// APIDocument is the stored shape of an app's own API.
type APIDocument struct {
	DeployID   string         `json:"deploy_id"`
	Source     string         `json:"source"`
	CapturedAt time.Time      `json:"captured_at"`
	Operations []APIOperation `json:"operations"`
	Truncated  bool           `json:"truncated"`
}

// APIDocument calls GET /api/v1/apps/{name}/api-document. deploy may be empty.
func (c *Client) APIDocument(ctx context.Context, app, deploy string) (APIDocument, error) {
	path := appPath(app) + "/api-document"
	if deploy != "" {
		path += "?" + url.Values{"deploy": {deploy}}.Encode()
	}
	return getJSON[APIDocument](ctx, c, path)
}

// CaptureAPIContract calls POST /api/v1/apps/{name}/api-changes/capture.
func (c *Client) CaptureAPIContract(ctx context.Context, app string) (ContractSide, error) {
	var out ContractSide
	err := c.do(ctx, http.MethodPost, appPath(app)+"/api-changes/capture", nil, &out)
	return out, err
}

// DeployPageCheck calls GET /api/v1/apps/{name}/deploys/{deployId}/page-check.
func (c *Client) DeployPageCheck(ctx context.Context, app, deploy string) (PageCheck, error) {
	return getJSON[PageCheck](ctx, c, appPath(app)+"/deploys/"+PathEscape(deploy)+"/page-check")
}

// RunPageCheck calls POST /api/v1/apps/{name}/page-check/run.
func (c *Client) RunPageCheck(ctx context.Context, app string) (PageCheck, error) {
	var out PageCheck
	err := c.do(ctx, http.MethodPost, appPath(app)+"/page-check/run", nil, &out)
	return out, err
}

// QueueHistory calls GET /api/v1/apps/{name}/queues/{database}/{queue}/history.
func (c *Client) QueueHistory(ctx context.Context, app, database, queue, prefix, window string) (QueueHistory, error) {
	q := url.Values{}
	if prefix != "" {
		q.Set("prefix", prefix)
	}
	if window != "" {
		q.Set("window", window)
	}
	path := appPath(app) + "/queues/" + PathEscape(database) + "/" + PathEscape(queue) + "/history"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[QueueHistory](ctx, c, path)
}
