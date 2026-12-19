package apiclient

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// PipelineScope picks the instance (empty Project) or one project.
type PipelineScope struct{ Project string }

// RunRef stands in for the app name in the run methods (get, logs, stream,
// retry, cancel, approvals, hold, artifacts). "@" cannot start an app name.
func (s PipelineScope) RunRef() string {
	if s.Project == "" {
		return instanceRunRef
	}
	return projectRunRefPrefix + s.Project
}

const (
	instanceRunRef      = "@instance"
	projectRunRefPrefix = "@project:"
)

// ScopeOfRunRef reports the shared scope a run ref names, if it names one.
func ScopeOfRunRef(app string) (PipelineScope, bool) { return scopeOfRunRef(app) }

func scopeOfRunRef(app string) (PipelineScope, bool) {
	if app == instanceRunRef {
		return PipelineScope{}, true
	}
	id, ok := strings.CutPrefix(app, projectRunRefPrefix)
	return PipelineScope{Project: id}, ok && id != ""
}

func (s PipelineScope) path(kind string, parts ...string) string {
	// ref: ff202c35c16f
	p := "/api/v1/instance/" + kind
	if s.Project != "" {
		p = "/api/v1/projects/" + PathEscape(s.Project) + "/scoped-" + kind
	}
	for _, part := range parts {
		p += "/" + PathEscape(part)
	}
	return p
}

// ListScopedPipelines lists the pipelines of the instance or a project.
func (c *Client) ListScopedPipelines(ctx context.Context, s PipelineScope) ([]PipelineResource, error) {
	var out []PipelineResource
	return out, c.do(ctx, http.MethodGet, s.path("pipelines"), nil, &out)
}

// GetScopedPipeline returns one instance or project pipeline with its YAML.
func (c *Client) GetScopedPipeline(ctx context.Context, s PipelineScope, name string) (PipelineResource, error) {
	var out PipelineResource
	return out, c.do(ctx, http.MethodGet, s.path("pipelines", name), nil, &out)
}

// CreateScopedPipeline creates an instance or project pipeline.
func (c *Client) CreateScopedPipeline(ctx context.Context, s PipelineScope, req PipelineSaveRequest) (PipelineResource, error) {
	var out PipelineResource
	return out, c.do(ctx, http.MethodPost, s.path("pipelines"), req, &out)
}

// UpdateScopedPipeline replaces an instance or project pipeline.
func (c *Client) UpdateScopedPipeline(ctx context.Context, s PipelineScope, name string, req PipelineSaveRequest) (PipelineResource, error) {
	var out PipelineResource
	return out, c.do(ctx, http.MethodPut, s.path("pipelines", name), req, &out)
}

// DeleteScopedPipeline removes an instance or project pipeline and its runs.
func (c *Client) DeleteScopedPipeline(ctx context.Context, s PipelineScope, name string) error {
	return c.do(ctx, http.MethodDelete, s.path("pipelines", name), nil, nil)
}

// StartScopedPipelineRun queues a run of an instance or project pipeline.
func (c *Client) StartScopedPipelineRun(ctx context.Context, s PipelineScope, name string, req PipelineStartRequest) (PipelineRunResource, error) {
	var out PipelineRunResource
	return out, c.do(ctx, http.MethodPost, s.path("pipelines", name, "runs"), req, &out)
}

// ListScopedPipelineRuns lists runs, optionally of one pipeline.
func (c *Client) ListScopedPipelineRuns(ctx context.Context, s PipelineScope, pipeline string, limit int) ([]PipelineRunResource, error) {
	q := "?limit=" + strconv.Itoa(limit)
	if pipeline != "" {
		q += "&pipeline=" + PathEscape(pipeline)
	}
	var out []PipelineRunResource
	return out, c.do(ctx, http.MethodGet, s.path("pipeline-runs")+q, nil, &out)
}

// GetScopedPipelineRun returns one run with its jobs and approvals.
func (c *Client) GetScopedPipelineRun(ctx context.Context, s PipelineScope, id string) (PipelineRunResource, error) {
	var out PipelineRunResource
	return out, c.do(ctx, http.MethodGet, s.path("pipeline-runs", id), nil, &out)
}

// ListScopedPipelineRunLogs returns a run's log lines after the given ID.
func (c *Client) ListScopedPipelineRunLogs(ctx context.Context, s PipelineScope, id string, after int64) ([]PipelineLogLine, error) {
	var out []PipelineLogLine
	return out, c.do(ctx, http.MethodGet, s.path("pipeline-runs", id, "logs")+"?after="+strconv.FormatInt(after, 10), nil, &out)
}

// CancelScopedPipelineRun cancels a run.
func (c *Client) CancelScopedPipelineRun(ctx context.Context, s PipelineScope, id string) error {
	return c.do(ctx, http.MethodPost, s.path("pipeline-runs", id, "cancel"), nil, nil)
}

// RerunScopedPipelineRun repeats a run.
func (c *Client) RerunScopedPipelineRun(ctx context.Context, s PipelineScope, id string) (PipelineRunResource, error) {
	var out PipelineRunResource
	return out, c.do(ctx, http.MethodPost, s.path("pipeline-runs", id, "rerun"), nil, &out)
}

// DecideScopedPipelineApproval approves or rejects a waiting gate.
func (c *Client) DecideScopedPipelineApproval(ctx context.Context, s PipelineScope, runID string, approvalID int64, decision, comment string) error {
	return c.do(ctx, http.MethodPost, s.path("pipeline-runs", runID, "approvals", strconv.FormatInt(approvalID, 10)),
		map[string]string{"decision": decision, "comment": comment}, nil)
}

// RetryScopedPipelineJob re-runs one job and what depends on it.
func (c *Client) RetryScopedPipelineJob(ctx context.Context, s PipelineScope, runID, job string) (PipelineJobsResult, error) {
	var out PipelineJobsResult
	return out, c.do(ctx, http.MethodPost, s.path("pipeline-runs", runID, "jobs", job, "retry"), nil, &out)
}

// RerunFailedScopedPipelineRun re-runs every job of a run that did not succeed.
func (c *Client) RerunFailedScopedPipelineRun(ctx context.Context, s PipelineScope, runID string) (PipelineJobsResult, error) {
	var out PipelineJobsResult
	return out, c.do(ctx, http.MethodPost, s.path("pipeline-runs", runID, "rerun")+"?failed=true", nil, &out)
}

// CancelScopedPipelineJob cancels one job and what depends on it.
func (c *Client) CancelScopedPipelineJob(ctx context.Context, s PipelineScope, runID, job string) error {
	return c.do(ctx, http.MethodPost, s.path("pipeline-runs", runID, "jobs", job, "cancel"), nil, nil)
}

// DecideScopedPipelineRunHold releases or rejects a run held for approval.
func (c *Client) DecideScopedPipelineRunHold(ctx context.Context, s PipelineScope, runID, decision string) error {
	return c.do(ctx, http.MethodPost, s.path("pipeline-runs", runID, "hold"), map[string]string{"decision": decision}, nil)
}

// ListScopedPipelineRunArtifacts lists the artifacts a run stored.
func (c *Client) ListScopedPipelineRunArtifacts(ctx context.Context, s PipelineScope, runID string) ([]PipelineArtifact, error) {
	var out []PipelineArtifact
	return out, c.do(ctx, http.MethodGet, s.path("pipeline-runs", runID, "artifacts"), nil, &out)
}

// DownloadScopedPipelineArtifact streams one artifact into w, returning its size and sha256.
func (c *Client) DownloadScopedPipelineArtifact(ctx context.Context, s PipelineScope, runID, artifactID string, w io.Writer) (int64, string, error) {
	return c.downloadPipelineArtifactAt(ctx, s.path("pipeline-runs", runID, "artifacts", artifactID, "download"), w)
}

// StreamScopedPipelineRunEvents follows a scoped run's log and status stream.
func (c *Client) StreamScopedPipelineRunEvents(ctx context.Context, s PipelineScope, id, job string, onEvent func(PipelineStreamEvent) error) error {
	return c.streamPipelineRunEventsAt(ctx, s.path("pipeline-runs", id, "logs", "stream"), job, onEvent)
}
