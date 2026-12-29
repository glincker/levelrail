package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/cronimport"
)

func jobsCollectionPath(app string) string {
	return "/api/v1/apps/" + PathEscape(app) + "/jobs"
}

func jobPath(app, id string) string {
	return jobsCollectionPath(app) + "/" + PathEscape(id)
}

// CreateJob calls POST /api/v1/apps/{name}/jobs.
func (c *Client) CreateJob(ctx context.Context, app string, req ScheduledTaskRequest) (ScheduledTaskResource, error) {
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodPost, jobsCollectionPath(app), req, &out)
	return out, err
}

// ListJobs calls GET /api/v1/apps/{name}/jobs.
func (c *Client) ListJobs(ctx context.Context, app string) ([]ScheduledTaskResource, error) {
	return getJSON[[]ScheduledTaskResource](ctx, c, jobsCollectionPath(app))
}

// GetJob calls GET /api/v1/apps/{name}/jobs/{id}; id may be the job's name.
func (c *Client) GetJob(ctx context.Context, app, id string) (ScheduledTaskResource, error) {
	return getJSON[ScheduledTaskResource](ctx, c, jobPath(app, id))
}

// UpdateJob calls PUT /api/v1/apps/{name}/jobs/{id}. Fields the request
// leaves out keep their stored value.
func (c *Client) UpdateJob(ctx context.Context, app, id string, req ScheduledTaskRequest) (ScheduledTaskResource, error) {
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodPut, jobPath(app, id), req, &out)
	return out, err
}

// DeleteJob calls DELETE /api/v1/apps/{name}/jobs/{id}.
func (c *Client) DeleteJob(ctx context.Context, app, id string) error {
	return c.del(ctx, jobPath(app, id))
}

// SetJobEnabled calls POST .../jobs/{id}/enable or /disable.
func (c *Client) SetJobEnabled(ctx context.Context, app, id string, enabled bool) (ScheduledTaskResource, error) {
	verb := "/disable"
	if enabled {
		verb = "/enable"
	}
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodPost, jobPath(app, id)+verb, nil, &out)
	return out, err
}

// RunJob calls POST .../jobs/{id}/run and returns the started run's ID in
// the response's RunID.
func (c *Client) RunJob(ctx context.Context, app, id string) (ScheduledTaskResource, error) {
	var out ScheduledTaskResource
	err := c.do(ctx, http.MethodPost, jobPath(app, id)+"/run", nil, &out)
	return out, err
}

// CancelJobRun calls POST .../jobs/{id}/runs/{run}/cancel.
func (c *Client) CancelJobRun(ctx context.Context, app, id, runID string) error {
	return c.do(ctx, http.MethodPost, jobPath(app, id)+"/runs/"+PathEscape(runID)+"/cancel", nil, nil)
}

// ListJobRuns calls GET .../jobs/{id}/runs, or the app-wide
// GET .../job-runs when id is empty. status and limit are optional filters.
func (c *Client) ListJobRuns(ctx context.Context, app, id, status string, limit int) ([]JobRunResource, error) {
	path := "/api/v1/apps/" + PathEscape(app) + "/job-runs"
	if id != "" {
		path = jobPath(app, id) + "/runs"
	}
	q := url.Values{}
	if status != "" {
		q.Set("status", status)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[[]JobRunResource](ctx, c, path)
}

// GetJobRun calls GET .../jobs/{id}/runs/{run}, including the output.
func (c *Client) GetJobRun(ctx context.Context, app, id, runID string) (JobRunResource, error) {
	return getJSON[JobRunResource](ctx, c, jobPath(app, id)+"/runs/"+PathEscape(runID))
}

// JobRunSearch narrows a run listing: status, output text, and a start-time range.
type JobRunSearch struct {
	Status, Grep, Since, Until string
	Limit                      int
}

// SearchJobRuns calls GET .../jobs/{id}/runs with the search query params.
func (c *Client) SearchJobRuns(ctx context.Context, app, id string, s JobRunSearch) ([]JobRunResource, error) {
	q := url.Values{}
	for k, v := range map[string]string{"status": s.Status, "grep": s.Grep, "since": s.Since, "until": s.Until} {
		if v != "" {
			q.Set(k, v)
		}
	}
	if s.Limit > 0 {
		q.Set("limit", strconv.Itoa(s.Limit))
	}
	path := jobPath(app, id) + "/runs"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[[]JobRunResource](ctx, c, path)
}

// JobRerunRequest changes the command or variables for one re-run.
type JobRerunRequest struct {
	Command []string          `json:"command,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// RerunJobRun calls POST .../jobs/{id}/runs/{run}/rerun and returns the new one-off job.
func (c *Client) RerunJobRun(ctx context.Context, app, id, runID string, req JobRerunRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/jobs/"+PathEscape(id)+"/runs/"+PathEscape(runID)+"/rerun", req, &out)
	return out, err
}

// RerunScheduledTaskRun calls POST .../scheduled-tasks/{id}/runs/{run}/rerun and returns the new one-off job.
func (c *Client) RerunScheduledTaskRun(ctx context.Context, app, id, runID string, req JobRerunRequest) (map[string]any, error) {
	var out map[string]any
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/scheduled-tasks/"+PathEscape(id)+"/runs/"+PathEscape(runID)+"/rerun", req, &out)
	return out, err
}

// CrontabPreview is POST /api/v1/apps/{name}/jobs/import-preview.
type CrontabPreview struct {
	Timezone string           `json:"timezone"`
	Jobs     []cronimport.Job `json:"jobs"`
	Skipped  []struct {
		Line int    `json:"line"`
		Code string `json:"code"`
		Ref  int    `json:"ref_line,omitempty"`
	} `json:"skipped"`
	EnvNames []string `json:"env_names"`
}

// PreviewCrontabImport asks the server which jobs a crontab would create; it writes nothing.
func (c *Client) PreviewCrontabImport(ctx context.Context, app, crontab, timezone string, system bool) (CrontabPreview, error) {
	var out CrontabPreview
	body := map[string]any{"crontab": crontab, "timezone": timezone, "system": system}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(app)+"/jobs/import-preview", body, &out)
	return out, err
}
