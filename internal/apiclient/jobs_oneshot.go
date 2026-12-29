package apiclient

import (
	"context"
	"net/http"
	"time"
)

// OneShotJobRequest is the body of POST /api/v1/jobs/runs.
type OneShotJobRequest struct {
	App            string    `json:"app"`
	Command        []string  `json:"command"`
	Completions    int       `json:"completions,omitempty"`
	Parallelism    int       `json:"parallelism,omitempty"`
	BackoffLimit   *int      `json:"backoff_limit,omitempty"`
	TimeoutSeconds int       `json:"timeout_seconds,omitempty"`
	Spark          *JobSpark `json:"spark,omitempty"`
	// Env overrides the app's variables for this job only.
	Env map[string]string `json:"env,omitempty"`
}

// OneShotJob is a one-shot job's status.
type OneShotJob struct {
	ID             string     `json:"id"`
	App            string     `json:"app"`
	State          string     `json:"state"`
	Completions    int        `json:"completions"`
	Parallelism    int        `json:"parallelism"`
	BackoffLimit   int        `json:"backoff_limit"`
	Succeeded      int        `json:"succeeded"`
	FailedAttempts int        `json:"failed_attempts"`
	Active         int        `json:"active"`
	RunIDs         []string   `json:"run_ids"`
	Message        string     `json:"message,omitempty"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	// Latest attempt's result; the server fills these on GET.
	ExitCode        *int   `json:"exit_code,omitempty"`
	RunStatus       string `json:"run_status,omitempty"`
	Output          string `json:"output,omitempty"`
	OutputTruncated bool   `json:"output_truncated,omitempty"`
	// OutputWithheld means the run printed output this token may not read (it lacks read_sensitive).
	OutputWithheld bool `json:"output_withheld,omitempty"`
	// OtherRunning is set on the start response: the app's one-off jobs already running.
	OtherRunning []OneShotSibling `json:"other_running,omitempty"`
}

// OneShotSibling is another one-off job of the same app that is still running.
type OneShotSibling struct {
	ID        string    `json:"id"`
	StartedAt time.Time `json:"started_at"`
	Active    int       `json:"active"`
}

// RunOneShotJob calls POST /api/v1/jobs/runs.
func (c *Client) RunOneShotJob(ctx context.Context, req OneShotJobRequest) (OneShotJob, error) {
	var out OneShotJob
	err := c.do(ctx, http.MethodPost, "/api/v1/jobs/runs", req, &out)
	return out, err
}

// CancelOneShotJob calls POST /api/v1/jobs/runs/{id}/cancel.
func (c *Client) CancelOneShotJob(ctx context.Context, id string) (OneShotJob, error) {
	var out OneShotJob
	err := c.do(ctx, http.MethodPost, "/api/v1/jobs/runs/"+PathEscape(id)+"/cancel", nil, &out)
	return out, err
}

// GetOneShotJob calls GET /api/v1/jobs/runs/{id}.
func (c *Client) GetOneShotJob(ctx context.Context, id string) (OneShotJob, error) {
	return getJSON[OneShotJob](ctx, c, "/api/v1/jobs/runs/"+PathEscape(id))
}
