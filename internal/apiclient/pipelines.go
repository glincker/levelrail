package apiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// PipelineResource mirrors internal/api's pipelineResource.
type PipelineResource struct {
	ID       string   `json:"id"`
	App      string   `json:"app"`
	Scope    string   `json:"scope,omitempty"`
	Project  string   `json:"project,omitempty"`
	Name     string   `json:"name"`
	Source   string   `json:"source"`
	Enabled  bool     `json:"enabled"`
	YAML     string   `json:"yaml,omitempty"`
	Triggers []string `json:"triggers,omitempty"`
	// Parameters are the values a run may set.
	Parameters []PipelineParameter `json:"parameters,omitempty"`
	Jobs       int                 `json:"jobs"`
	LastRun    *RunBrief           `json:"last_run,omitempty"`
	CreatedAt  time.Time           `json:"created_at"`
	UpdatedAt  time.Time           `json:"updated_at"`
	SourceSHA  string              `json:"source_sha,omitempty"`
	Diverged   bool                `json:"diverged,omitempty"`
}

// RunBrief is a pipeline's most recent run summary.
type RunBrief struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Status string `json:"status"`
}

// PipelineIssue is one validation problem in a pipeline definition.
type PipelineIssue struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// PipelineValidation is the result of POST /api/v1/pipelines/validate.
type PipelineValidation struct {
	Valid    bool            `json:"valid"`
	Issues   []PipelineIssue `json:"issues"`
	Triggers []string        `json:"triggers,omitempty"`
	Jobs     int             `json:"jobs,omitempty"`
}

// PipelineUpstream is the run that started a pipeline triggered run.
type PipelineUpstream struct {
	RunID    string `json:"run_id"`
	Pipeline string `json:"pipeline"`
}

// PipelineRunResource mirrors internal/api's pipelineRunResource.
type PipelineRunResource struct {
	ID           string            `json:"id"`
	PipelineID   string            `json:"pipeline_id"`
	PipelineName string            `json:"pipeline_name"`
	App          string            `json:"app"`
	Scope        string            `json:"scope,omitempty"`
	Project      string            `json:"project,omitempty"`
	Number       int               `json:"number"`
	Trigger      string            `json:"trigger"`
	Actor        string            `json:"actor,omitempty"`
	Ref          string            `json:"ref,omitempty"`
	CommitSHA    string            `json:"commit_sha,omitempty"`
	Inputs       map[string]string `json:"inputs,omitempty"`
	RerunNote    string            `json:"rerun_note,omitempty"`
	PayloadBytes int               `json:"payload_bytes,omitempty"`
	PayloadType  string            `json:"payload_type,omitempty"`
	Upstream     *PipelineUpstream `json:"upstream,omitempty"`
	Alert        *PipelineAlert    `json:"alert,omitempty"`
	Status       string            `json:"status"`
	Reason       string            `json:"reason,omitempty"`
	CreatedAt    time.Time         `json:"created_at"`
	StartedAt    *time.Time        `json:"started_at,omitempty"`
	FinishedAt   *time.Time        `json:"finished_at,omitempty"`
	Jobs         []PipelineJobView `json:"jobs,omitempty"`
	// ComputeSeconds sums the job run times; CostMicros is the estimate in millionths, absent when no rate is set.
	ComputeSeconds int64              `json:"compute_seconds,omitempty"`
	CostMicros     int64              `json:"cost_micros,omitempty"`
	Approvals      []PipelineApproval `json:"approvals,omitempty"`
	Hold           *PipelineHold      `json:"hold,omitempty"`
	Report         *PipelineReport    `json:"report,omitempty"`
}

// PipelineReport mirrors internal/api's pipelineReport: the run's commit
// status as posted to the git forge.
type PipelineReport struct {
	Provider string `json:"provider,omitempty"`
	State    string `json:"state,omitempty"`
	URL      string `json:"url,omitempty"`
	Warning  string `json:"warning,omitempty"`
}

// PipelineJobView is one job of a run with its steps.
type PipelineJobView struct {
	Key        string              `json:"key"`
	Name       string              `json:"name"`
	Stage      string              `json:"stage,omitempty"`
	Needs      []string            `json:"needs"`
	Matrix     map[string]string   `json:"matrix,omitempty"`
	NodeID     string              `json:"node_id,omitempty"`
	Status     string              `json:"status"`
	Reason     string              `json:"reason,omitempty"`
	Attempt    int                 `json:"attempt"`
	Outputs    map[string]string   `json:"outputs,omitempty"`
	StartedAt  *time.Time          `json:"started_at,omitempty"`
	FinishedAt *time.Time          `json:"finished_at,omitempty"`
	Steps      []PipelineStepView  `json:"steps"`
	TestReport *PipelineTestReport `json:"test_report,omitempty"`
}

// PipelineTestReport is the parsed test reports of one job.
type PipelineTestReport struct {
	Files      int                   `json:"files"`
	Total      int                   `json:"total"`
	Failed     int                   `json:"failed"`
	Errored    int                   `json:"errored"`
	Skipped    int                   `json:"skipped"`
	DurationMS int64                 `json:"duration_ms"`
	Truncated  bool                  `json:"truncated,omitempty"`
	Failures   []PipelineTestFailure `json:"failures,omitempty"`
	Warnings   []string              `json:"warnings,omitempty"`
	Coverage   *PipelineCoverage     `json:"coverage,omitempty"`
	Muted      []string              `json:"muted,omitempty"`
}

// PipelineCoverage is the coverage summary a job's coverage reports added up to.
type PipelineCoverage struct {
	Format          string  `json:"format"`
	LinesCovered    int64   `json:"lines_covered"`
	LinesTotal      int64   `json:"lines_total"`
	BranchesCovered int64   `json:"branches_covered,omitempty"`
	BranchesTotal   int64   `json:"branches_total,omitempty"`
	Percent         float64 `json:"percent"`
}

// PipelineTestFailure is one failed test case.
type PipelineTestFailure struct {
	Suite   string `json:"suite,omitempty"`
	Class   string `json:"class,omitempty"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Message string `json:"message,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// PipelineStepView is one step of a job.
type PipelineStepView struct {
	Index      int        `json:"index"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Status     string     `json:"status"`
	Reason     string     `json:"reason,omitempty"`
	ExitCode   *int       `json:"exit_code,omitempty"`
	Attempt    int        `json:"attempt"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// PipelineApproval is one manual approval gate of a run.
type PipelineApproval struct {
	ID              int64      `json:"id"`
	Job             string     `json:"job"`
	StepIndex       int        `json:"step_index"`
	Message         string     `json:"message"`
	RequiredAbility string     `json:"required_ability"`
	Decision        string     `json:"decision,omitempty"`
	DecidedBy       string     `json:"decided_by,omitempty"`
	Comment         string     `json:"comment,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	DecidedAt       *time.Time `json:"decided_at,omitempty"`
}

// PipelineLogLine is one output line of a run.
type PipelineLogLine struct {
	ID     int64     `json:"id"`
	Job    string    `json:"job"`
	Step   int       `json:"step"`
	Stream string    `json:"stream"`
	Line   string    `json:"line"`
	Time   time.Time `json:"time"`
}

// PipelineSaveRequest is the body of create and update.
type PipelineSaveRequest struct {
	Name    string `json:"name,omitempty"`
	YAML    string `json:"yaml"`
	Enabled *bool  `json:"enabled,omitempty"`
}

// PipelineStartRequest is the body of a manual or API run.
type PipelineStartRequest struct {
	Ref    string            `json:"ref,omitempty"`
	SHA    string            `json:"sha,omitempty"`
	Inputs map[string]string `json:"inputs,omitempty"`
}

// BrandShortName reads the control plane's brand short name from the public
// GET /api/v1/brand, used to find the branded pipeline directory in a repo.
func (c *Client) BrandShortName(ctx context.Context) (string, error) {
	var out struct {
		ShortName string `json:"ShortName"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/brand", nil, &out); err != nil {
		return "", err
	}
	return out.ShortName, nil
}

func pipelinePath(app string, parts ...string) string {
	p := "/api/v1/apps/" + PathEscape(app)
	if scope, ok := scopeOfRunRef(app); ok && len(parts) > 0 {
		p, parts = scope.path(parts[0]), parts[1:]
	}
	for _, s := range parts {
		p += "/" + PathEscape(s)
	}
	return p
}

// ListPipelines calls GET /api/v1/apps/{app}/pipelines.
func (c *Client) ListPipelines(ctx context.Context, app string) ([]PipelineResource, error) {
	var out []PipelineResource
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipelines"), nil, &out)
}

// GetPipeline calls GET /api/v1/apps/{app}/pipelines/{name}.
func (c *Client) GetPipeline(ctx context.Context, app, name string) (PipelineResource, error) {
	var out PipelineResource
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipelines", name), nil, &out)
}

// CreatePipeline calls POST /api/v1/apps/{app}/pipelines.
func (c *Client) CreatePipeline(ctx context.Context, app string, req PipelineSaveRequest) (PipelineResource, error) {
	var out PipelineResource
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipelines"), req, &out)
}

// UpdatePipeline calls PUT /api/v1/apps/{app}/pipelines/{name}.
func (c *Client) UpdatePipeline(ctx context.Context, app, name string, req PipelineSaveRequest) (PipelineResource, error) {
	var out PipelineResource
	return out, c.do(ctx, http.MethodPut, pipelinePath(app, "pipelines", name), req, &out)
}

// DeletePipeline calls DELETE /api/v1/apps/{app}/pipelines/{name}.
func (c *Client) DeletePipeline(ctx context.Context, app, name string) error {
	return c.del(ctx, pipelinePath(app, "pipelines", name))
}

// ValidatePipeline calls POST /api/v1/pipelines/validate.
func (c *Client) ValidatePipeline(ctx context.Context, yamlText string) (PipelineValidation, error) {
	var out PipelineValidation
	return out, c.do(ctx, http.MethodPost, "/api/v1/pipelines/validate", PipelineSaveRequest{YAML: yamlText}, &out)
}

// PipelineEdit is the result of POST /api/v1/pipelines/edit.
type PipelineEdit struct {
	YAML        string          `json:"yaml"`
	Diagnostics []PipelineIssue `json:"diagnostics"`
}

// EditPipeline calls POST /api/v1/pipelines/edit; each op is one JSON object.
func (c *Client) EditPipeline(ctx context.Context, yamlText string, ops []json.RawMessage) (PipelineEdit, error) {
	var out PipelineEdit
	req := struct {
		YAML string            `json:"yaml"`
		Ops  []json.RawMessage `json:"ops"`
	}{yamlText, ops}
	return out, c.do(ctx, http.MethodPost, "/api/v1/pipelines/edit", req, &out)
}

// StartPipelineRun calls POST /api/v1/apps/{app}/pipelines/{name}/runs.
func (c *Client) StartPipelineRun(ctx context.Context, app, name string, req PipelineStartRequest) (PipelineRunResource, error) {
	var out PipelineRunResource
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipelines", name, "runs"), req, &out)
}

// ListPipelineRuns calls GET /api/v1/apps/{app}/pipeline-runs.
func (c *Client) ListPipelineRuns(ctx context.Context, app, pipeline string, limit int) ([]PipelineRunResource, error) {
	q := url.Values{}
	if pipeline != "" {
		q.Set("pipeline", pipeline)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := pipelinePath(app, "pipeline-runs")
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out []PipelineRunResource
	return out, c.do(ctx, http.MethodGet, path, nil, &out)
}

// GetPipelineRun calls GET /api/v1/apps/{app}/pipeline-runs/{id}.
func (c *Client) GetPipelineRun(ctx context.Context, app, id string) (PipelineRunResource, error) {
	var out PipelineRunResource
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipeline-runs", id), nil, &out)
}

// ListPipelineRunLogs calls GET .../pipeline-runs/{id}/logs. job filters to
// one job key and after resumes past a line ID.
func (c *Client) ListPipelineRunLogs(ctx context.Context, app, id, job string, after int64, limit int) ([]PipelineLogLine, error) {
	q := url.Values{}
	if job != "" {
		q.Set("job", job)
	}
	if after > 0 {
		q.Set("after", strconv.FormatInt(after, 10))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := pipelinePath(app, "pipeline-runs", id, "logs")
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out []PipelineLogLine
	return out, c.do(ctx, http.MethodGet, path, nil, &out)
}

// StreamPipelineRunLogs follows GET .../pipeline-runs/{id}/logs/stream until
// the run finishes or ctx is cancelled.
func (c *Client) StreamPipelineRunLogs(ctx context.Context, app, id, job string, onLine func(PipelineLogLine) error) error {
	path := pipelinePath(app, "pipeline-runs", id, "logs", "stream")
	if job != "" {
		path += "?job=" + url.QueryEscape(job)
	}
	return streamSSE(ctx, c, http.MethodGet, path, nil, func(l PipelineLogLine) error {
		if l.ID == 0 {
			return nil
		}
		return onLine(l)
	})
}

// CancelPipelineRun calls POST .../pipeline-runs/{id}/cancel.
func (c *Client) CancelPipelineRun(ctx context.Context, app, id string) error {
	return c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", id, "cancel"), nil, nil)
}

// RerunPipelineRun calls POST .../pipeline-runs/{id}/rerun.
func (c *Client) RerunPipelineRun(ctx context.Context, app, id string) (PipelineRunResource, error) {
	var out PipelineRunResource
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", id, "rerun"), nil, &out)
}

// DecidePipelineApproval calls POST .../pipeline-runs/{id}/approvals/{approval}.
func (c *Client) DecidePipelineApproval(ctx context.Context, app, runID string, approvalID int64, decision, comment string) error {
	body := map[string]string{"decision": decision, "comment": comment}
	return c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", runID, "approvals", fmt.Sprint(approvalID)), body, nil)
}

// ProjectPipelineResource mirrors internal/api's projectPipelineResource.
type ProjectPipelineResource struct {
	Project   string    `json:"project"`
	Name      string    `json:"name"`
	YAML      string    `json:"yaml,omitempty"`
	Jobs      int       `json:"jobs"`
	Valid     bool      `json:"valid"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func projectPipelinePath(project string, parts ...string) string {
	p := "/api/v1/projects/" + PathEscape(project) + "/pipelines"
	for _, s := range parts {
		p += "/" + PathEscape(s)
	}
	return p
}

// ListProjectPipelines calls GET /api/v1/projects/{project}/pipelines.
func (c *Client) ListProjectPipelines(ctx context.Context, project string) ([]ProjectPipelineResource, error) {
	var out []ProjectPipelineResource
	return out, c.do(ctx, http.MethodGet, projectPipelinePath(project), nil, &out)
}

// SaveProjectPipeline calls PUT /api/v1/projects/{project}/pipelines/{name}.
func (c *Client) SaveProjectPipeline(ctx context.Context, project, name, yamlText string) (ProjectPipelineResource, error) {
	var out ProjectPipelineResource
	return out, c.do(ctx, http.MethodPut, projectPipelinePath(project, name), PipelineSaveRequest{Name: name, YAML: yamlText}, &out)
}

// ApplyProjectPipeline calls POST /api/v1/projects/{project}/pipelines/{name}/apply.
func (c *Client) ApplyProjectPipeline(ctx context.Context, project, name, app string) (PipelineResource, error) {
	var out PipelineResource
	return out, c.do(ctx, http.MethodPost, projectPipelinePath(project, name, "apply"), map[string]string{"app": app}, &out)
}

// DeleteProjectPipeline calls DELETE /api/v1/projects/{project}/pipelines/{name}.
func (c *Client) DeleteProjectPipeline(ctx context.Context, project, name string) error {
	return c.del(ctx, projectPipelinePath(project, name))
}

// ArtifactRetentionResource is a project's pipeline artifact limits; Own is false when the global defaults apply.
type ArtifactRetentionResource struct {
	ProjectID string `json:"project_id"`
	KeepRuns  int    `json:"keep_runs"`
	KeepDays  int    `json:"keep_days"`
	Own       bool   `json:"own"`
}

func artifactRetentionPath(project string) string {
	return "/api/v1/projects/" + PathEscape(project) + "/artifact-retention"
}

// GetArtifactRetention calls GET /api/v1/projects/{project}/artifact-retention.
func (c *Client) GetArtifactRetention(ctx context.Context, project string) (ArtifactRetentionResource, error) {
	var out ArtifactRetentionResource
	return out, c.do(ctx, http.MethodGet, artifactRetentionPath(project), nil, &out)
}

// SetArtifactRetention calls PUT /api/v1/projects/{project}/artifact-retention.
func (c *Client) SetArtifactRetention(ctx context.Context, project string, keepRuns, keepDays int) (ArtifactRetentionResource, error) {
	var out ArtifactRetentionResource
	body := map[string]int{"keep_runs": keepRuns, "keep_days": keepDays}
	return out, c.do(ctx, http.MethodPut, artifactRetentionPath(project), body, &out)
}

// ClearArtifactRetention calls DELETE /api/v1/projects/{project}/artifact-retention.
func (c *Client) ClearArtifactRetention(ctx context.Context, project string) error {
	return c.del(ctx, artifactRetentionPath(project))
}

// PipelineAlert is the alert that started a run.
type PipelineAlert struct {
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
	App      string `json:"app,omitempty"`
}
