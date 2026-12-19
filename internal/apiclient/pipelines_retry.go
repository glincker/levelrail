package apiclient

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// PipelineJobsResult is the answer to a retry: the jobs queued to run again.
type PipelineJobsResult struct {
	Status string   `json:"status"`
	Jobs   []string `json:"jobs,omitempty"`
}

// RerunFailedPipelineRun calls POST .../pipeline-runs/{id}/rerun?failed=true.
func (c *Client) RerunFailedPipelineRun(ctx context.Context, app, id string) (PipelineJobsResult, error) {
	var out PipelineJobsResult
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", id, "rerun")+"?failed=true", nil, &out)
}

// RetryPipelineJob calls POST .../pipeline-runs/{id}/jobs/{key}/retry.
func (c *Client) RetryPipelineJob(ctx context.Context, app, id, job string) (PipelineJobsResult, error) {
	var out PipelineJobsResult
	return out, c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", id, "jobs", job, "retry"), nil, &out)
}

// CancelPipelineJob calls POST .../pipeline-runs/{id}/jobs/{key}/cancel.
func (c *Client) CancelPipelineJob(ctx context.Context, app, id, job string) error {
	return c.do(ctx, http.MethodPost, pipelinePath(app, "pipeline-runs", id, "jobs", job, "cancel"), nil, nil)
}

// PipelineStatusEvent is a typed "status" stream event for a run, job or step.
type PipelineStatusEvent struct {
	Scope  string `json:"scope"`
	Job    string `json:"job,omitempty"`
	Step   *int   `json:"step,omitempty"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// PipelineStageEvent is a typed "stage" stream event: a job's timing and node.
type PipelineStageEvent struct {
	Job        string `json:"job"`
	Name       string `json:"name"`
	StageName  string `json:"stage,omitempty"`
	Status     string `json:"status"`
	DurationMS int64  `json:"duration_ms"`
	Node       string `json:"node,omitempty"`
	NodeWhy    string `json:"node_why,omitempty"`
}

// PipelineCacheEvent is a typed "cache" stream event for a finished job.
type PipelineCacheEvent struct {
	Job   string            `json:"job"`
	Cache PipelineCacheInfo `json:"cache"`
}

// PipelineCacheInfo is the cache outcome of a job.
type PipelineCacheInfo struct {
	State     string `json:"state"`
	Key       string `json:"key,omitempty"`
	MissStep  string `json:"miss_step,omitempty"`
	MissCause string `json:"miss_cause,omitempty"`
	Vertices  int    `json:"vertices,omitempty"`
	Cached    int    `json:"cached,omitempty"`
}

// PipelineStreamEvent is one decoded server-sent event. Name is empty for a
// plain log line; only the field matching Name is set. Raw is the payload as sent.
type PipelineStreamEvent struct {
	Name   string
	Raw    json.RawMessage
	Line   *PipelineLogLine
	Status *PipelineStatusEvent
	Stage  *PipelineStageEvent
	Cache  *PipelineCacheEvent
}

// StreamPipelineRunEvents follows GET .../pipeline-runs/{id}/logs/stream and
// hands over log lines and the typed status, stage and cache events.
func (c *Client) StreamPipelineRunEvents(ctx context.Context, app, id, job string, onEvent func(PipelineStreamEvent) error) error {
	return c.streamPipelineRunEventsAt(ctx, pipelinePath(app, "pipeline-runs", id, "logs", "stream"), job, onEvent)
}

func (c *Client) streamPipelineRunEventsAt(ctx context.Context, path, job string, onEvent func(PipelineStreamEvent) error) error {
	if job != "" {
		path += "?job=" + url.QueryEscape(job)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil) //nolint:gosec // c.baseURL is the operator-supplied API target this client exists to call
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set(headerAuthorization, bearerPrefix+c.token)
	}
	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}
	resp, err := (&http.Client{Transport: c.hc.Transport}).Do(req) //nolint:gosec // same target as above
	if err != nil {
		return fmt.Errorf("request GET %s: %w", c.baseURL+path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeResponse(resp, nil)
	}
	return readPipelineEvents(resp.Body, onEvent)
}

func readPipelineEvents(r io.Reader, onEvent func(PipelineStreamEvent) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	name := ""
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			name = ""
			continue
		}
		if n, ok := strings.CutPrefix(line, "event: "); ok {
			name = n
			continue
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		ev, ok := decodePipelineEvent(name, data)
		if !ok {
			continue
		}
		if err := onEvent(ev); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read log stream: %w", err)
	}
	return nil
}

func decodePipelineEvent(name, data string) (PipelineStreamEvent, bool) {
	ev := PipelineStreamEvent{Name: name, Raw: json.RawMessage(data)}
	var err error
	switch name {
	case "":
		var l PipelineLogLine
		err = json.Unmarshal([]byte(data), &l)
		if l.ID == 0 {
			return ev, false
		}
		ev.Line = &l
	case "status":
		ev.Status = &PipelineStatusEvent{}
		err = json.Unmarshal([]byte(data), ev.Status)
	case "stage":
		ev.Stage = &PipelineStageEvent{}
		err = json.Unmarshal([]byte(data), ev.Stage)
	case "cache":
		ev.Cache = &PipelineCacheEvent{}
		err = json.Unmarshal([]byte(data), ev.Cache)
	default:
		return ev, false
	}
	return ev, err == nil
}

// PipelineStepCacheEntry is one stored step cache entry.
type PipelineStepCacheEntry struct {
	Family    string `json:"family"`
	Key       string `json:"key"`
	SizeBytes int64  `json:"size_bytes"`
	UpdatedAt string `json:"updated_at"`
}

// PipelineStepCache lists an app's step cache entries.
type PipelineStepCache struct {
	App        string                   `json:"app"`
	Entries    []PipelineStepCacheEntry `json:"entries"`
	TotalBytes int64                    `json:"total_bytes"`
}

// PipelineStepCacheCleared is the answer to clearing an app's step cache.
type PipelineStepCacheCleared struct {
	App        string `json:"app"`
	Removed    int    `json:"removed"`
	FreedBytes int64  `json:"freed_bytes"`
}

// GetPipelineStepCache calls GET .../pipeline-cache.
func (c *Client) GetPipelineStepCache(ctx context.Context, app string) (PipelineStepCache, error) {
	var out PipelineStepCache
	return out, c.do(ctx, http.MethodGet, pipelinePath(app, "pipeline-cache"), nil, &out)
}

// ClearPipelineStepCache calls DELETE .../pipeline-cache.
func (c *Client) ClearPipelineStepCache(ctx context.Context, app string) (PipelineStepCacheCleared, error) {
	var out PipelineStepCacheCleared
	return out, c.do(ctx, http.MethodDelete, pipelinePath(app, "pipeline-cache"), nil, &out)
}

// PipelineCacheVolume is one job cache volume on the control plane node.
type PipelineCacheVolume struct {
	Name      string `json:"name"`
	PR        bool   `json:"pr"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
	InUse     bool   `json:"in_use"`
}

// PipelineCacheVolumes lists the job cache volumes.
type PipelineCacheVolumes struct {
	Volumes    []PipelineCacheVolume `json:"volumes"`
	TotalBytes int64                 `json:"total_bytes"`
}

// PipelineCacheVolumePrune is the outcome of a cache volume eviction pass.
type PipelineCacheVolumePrune struct {
	DryRun     bool                  `json:"dry_run"`
	LimitBytes int64                 `json:"limit_bytes"`
	TotalBytes int64                 `json:"total_bytes"`
	Removed    []PipelineCacheVolume `json:"removed"`
	FreedBytes int64                 `json:"freed_bytes"`
	Over       int64                 `json:"over_bytes"`
}

// ListPipelineCacheVolumes calls GET /api/v1/pipelines/cache-volumes.
func (c *Client) ListPipelineCacheVolumes(ctx context.Context) (PipelineCacheVolumes, error) {
	var out PipelineCacheVolumes
	return out, c.do(ctx, http.MethodGet, "/api/v1/pipelines/cache-volumes", nil, &out)
}

// PrunePipelineCacheVolumes calls POST /api/v1/pipelines/cache-volumes/prune.
func (c *Client) PrunePipelineCacheVolumes(ctx context.Context, dryRun bool) (PipelineCacheVolumePrune, error) {
	var out PipelineCacheVolumePrune
	return out, c.do(ctx, http.MethodPost, "/api/v1/pipelines/cache-volumes/prune", map[string]bool{"dry_run": dryRun}, &out)
}
