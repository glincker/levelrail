package apiclient

import (
	"context"
	"net/http"
)

// PipelineFix is a typed suggestion for a failed job.
type PipelineFix struct {
	Code   string `json:"code"`
	Kind   string `json:"kind"`
	Job    string `json:"job"`
	Target string `json:"target,omitempty"`
	Hint   string `json:"hint"`
	Match  string `json:"match"`
}

// PipelineFixResult is the outcome of applying a fix.
type PipelineFixResult struct {
	Pipeline string `json:"pipeline"`
	Run      string `json:"run,omitempty"`
}

// PipelineJobInsight is one job's stats over recent runs.
type PipelineJobInsight struct {
	Job         string  `json:"job"`
	Runs        int     `json:"runs"`
	Failures    int     `json:"failures"`
	FailureRate float64 `json:"failure_rate"`
	P50Seconds  int64   `json:"p50_seconds"`
	LastSeconds int64   `json:"last_seconds"`
	Flaky       bool    `json:"flaky"`
	FlakyReason string  `json:"flaky_reason,omitempty"`
}

// PipelineJobDelta is a job's duration change between two runs.
type PipelineJobDelta struct {
	Job             string  `json:"job"`
	BaselineSeconds int64   `json:"baseline_seconds"`
	CurrentSeconds  int64   `json:"current_seconds"`
	DeltaSeconds    int64   `json:"delta_seconds"`
	DeltaPercent    float64 `json:"delta_percent"`
}

// PipelineStepInsight is one step's stats, listed when it failed or is flaky.
type PipelineStepInsight struct {
	Job         string  `json:"job"`
	Step        string  `json:"step"`
	Runs        int     `json:"runs"`
	Failures    int     `json:"failures"`
	FailureRate float64 `json:"failure_rate"`
	P50Seconds  int64   `json:"p50_seconds"`
	Flaky       bool    `json:"flaky"`
	FlakyReason string  `json:"flaky_reason,omitempty"`
}

// PipelineRunPoint is one run on the duration trend.
type PipelineRunPoint struct {
	RunID           string `json:"run_id"`
	Number          int    `json:"number"`
	Status          string `json:"status"`
	DurationSeconds int64  `json:"duration_seconds"`
	ComputeSeconds  int64  `json:"compute_seconds"`
	CostMicros      int64  `json:"cost_micros,omitempty"`
}

// PipelineInsights is the run-over-run view of one pipeline.
type PipelineInsights struct {
	Window       int                   `json:"window"`
	Jobs         []PipelineJobInsight  `json:"jobs"`
	Steps        []PipelineStepInsight `json:"steps"`
	Trend        []PipelineRunPoint    `json:"trend"`
	TrendPercent float64               `json:"trend_percent"`
	RateMicros   int64                 `json:"rate_micros,omitempty"`
	CostMicros   int64                 `json:"cost_micros,omitempty"`
	DiffRunID    string                `json:"diff_run_id,omitempty"`
	DiffBaseID   string                `json:"diff_base_run_id,omitempty"`
	Diff         []PipelineJobDelta    `json:"diff"`
}

// ListPipelineRunFixes calls GET .../pipeline-runs/{id}/fixes.
func (c *Client) ListPipelineRunFixes(ctx context.Context, app, runID string) ([]PipelineFix, error) {
	var out []PipelineFix
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipeline-runs", runID, "fixes"), nil, &out)
}

// ApplyPipelineRunFix calls POST .../pipeline-runs/{id}/fixes/apply.
func (c *Client) ApplyPipelineRunFix(ctx context.Context, app, runID, kind, job string, rerun bool) (PipelineFixResult, error) {
	var out PipelineFixResult
	body := map[string]any{"kind": kind, "job": job, "rerun": rerun}
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", runID, "fixes", "apply"), body, &out)
}

// GetPipelineInsights calls GET .../pipelines/{name}/insights.
func (c *Client) GetPipelineInsights(ctx context.Context, app, name string) (PipelineInsights, error) {
	var out PipelineInsights
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipelines", name, "insights"), nil, &out)
}

// PipelineFixRequest is the structured context assembled for a failed run:
// the failing step's output tail, the definition and the commit.
type PipelineFixRequest struct {
	RunID      string        `json:"run_id"`
	App        string        `json:"app"`
	Pipeline   string        `json:"pipeline"`
	Number     int           `json:"number"`
	Ref        string        `json:"ref,omitempty"`
	CommitSHA  string        `json:"commit_sha,omitempty"`
	Job        string        `json:"job,omitempty"`
	Step       string        `json:"step,omitempty"`
	ExitCode   *int          `json:"exit_code,omitempty"`
	Reason     string        `json:"reason,omitempty"`
	LogTail    []string      `json:"log_tail"`
	Definition string        `json:"definition"`
	Known      []PipelineFix `json:"known_fixes"`
	CreatedAt  string        `json:"created_at"`
}

// ProposePipelineRunFix calls POST .../pipeline-runs/{id}/fix-request.
func (c *Client) ProposePipelineRunFix(ctx context.Context, app, runID string) (PipelineFixRequest, error) {
	var out PipelineFixRequest
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", runID, "fix-request"), nil, &out)
}

// GetPipelineRunFixRequest calls GET .../pipeline-runs/{id}/fix-request.
func (c *Client) GetPipelineRunFixRequest(ctx context.Context, app, runID string) (PipelineFixRequest, error) {
	var out PipelineFixRequest
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipeline-runs", runID, "fix-request"), nil, &out)
}
