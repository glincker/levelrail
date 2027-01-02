package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// BulkAppsRequest is POST /api/v1/apps/bulk's body.
type BulkAppsRequest struct {
	Action       string   `json:"action"`
	Names        []string `json:"names,omitempty"`
	Tag          string   `json:"tag,omitempty"`
	Environment  string   `json:"environment,omitempty"`
	Project      string   `json:"project,omitempty"`
	Value        string   `json:"value,omitempty"`
	DryRun       bool     `json:"dry_run,omitempty"`
	ConfirmNames []string `json:"confirm_names,omitempty"`
	ConfirmCount int      `json:"confirm_count,omitempty"`
	BatchSize    int      `json:"batch_size,omitempty"`
	PauseSeconds int      `json:"pause_seconds,omitempty"`
	HaltOnFail   bool     `json:"halt_on_fail,omitempty"`
	Replicas     *int     `json:"replicas,omitempty"`
	MinReplicas  *int     `json:"min_replicas,omitempty"`
	MaxReplicas  *int     `json:"max_replicas,omitempty"`
	MemoryBytes  *int64   `json:"memory_bytes,omitempty"`
	NanoCPUs     *int64   `json:"nano_cpus,omitempty"`
	EnvKey       string   `json:"env_key,omitempty"`
	EnvValue     *string  `json:"env_value,omitempty"`
	// Force overrides disruption budgets for restart and stop, sent as ?force=true.
	Force bool `json:"-"`
}

// BulkAppResult is one app's outcome in a bulk response.
type BulkAppResult struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
}

// BulkAppsResponse is the 207 body of POST /api/v1/apps/bulk.
type BulkAppsResponse struct {
	Action  string          `json:"action"`
	DryRun  bool            `json:"dry_run"`
	Results []BulkAppResult `json:"results"`
	Counts  map[string]int  `json:"counts"`
}

// BulkApps calls POST /api/v1/apps/bulk.
func (c *Client) BulkApps(ctx context.Context, req BulkAppsRequest) (BulkAppsResponse, error) {
	var out BulkAppsResponse
	path := "/api/v1/apps/bulk"
	if req.Force {
		path += "?force=true"
	}
	err := c.do(ctx, http.MethodPost, path, req, &out)
	return out, err
}

// AppsSummary is GET /api/v1/apps-summary's body.
type AppsSummary struct {
	Total     int `json:"total"`
	Running   int `json:"running"`
	Failing   int `json:"failing"`
	Deploying int `json:"deploying"`
	Stopped   int `json:"stopped"`
	Unknown   int `json:"unknown"`
	Asleep    int `json:"asleep"`
}

// AppListQuery narrows GET /api/v1/apps and /api/v1/apps-summary.
type AppListQuery struct {
	Q, Project, Environment string
	Tags                    []string
	Limit, Offset           int
	AnyTag                  bool // match any of Tags instead of all
}

func (q AppListQuery) values() url.Values {
	v := url.Values{}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if q.Project != "" {
		v.Set("project", q.Project)
	}
	if q.Environment != "" {
		v.Set("environment", q.Environment)
	}
	for _, t := range q.Tags {
		v.Add("tag", t)
	}
	if q.AnyTag {
		v.Set("tag_match", "any")
	}
	if q.Limit > 0 {
		v.Set("limit", strconv.Itoa(q.Limit))
	}
	if q.Offset > 0 {
		v.Set("offset", strconv.Itoa(q.Offset))
	}
	return v
}

// ListAppsFiltered calls GET /api/v1/apps with filters.
func (c *Client) ListAppsFiltered(ctx context.Context, q AppListQuery) ([]AppResource, error) {
	var out []AppResource
	path := "/api/v1/apps"
	if enc := q.values().Encode(); enc != "" {
		path += "?" + enc
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// GetAppsSummary calls GET /api/v1/apps-summary.
func (c *Client) GetAppsSummary(ctx context.Context, q AppListQuery) (AppsSummary, error) {
	var out AppsSummary
	path := "/api/v1/apps-summary"
	if enc := q.values().Encode(); enc != "" {
		path += "?" + enc
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}
