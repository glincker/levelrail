package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// BuildHint is the deterministic diagnosis attached to a failed build.
type BuildHint struct {
	Code        string `json:"code"`
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	Suggestion  string `json:"suggestion,omitempty"`
	Fix         string `json:"fix,omitempty"`
}

// BuildResource is one row of the build center.
type BuildResource struct {
	ID              string           `json:"id"`
	App             string           `json:"app"`
	Status          string           `json:"status"`
	Source          string           `json:"source"`
	Branch          string           `json:"branch,omitempty"`
	CommitSHA       string           `json:"commit_sha,omitempty"`
	Image           string           `json:"image,omitempty"`
	QueuedAt        *time.Time       `json:"queued_at,omitempty"`
	StartedAt       time.Time        `json:"started_at"`
	FinishedAt      *time.Time       `json:"finished_at,omitempty"`
	DurationSeconds *float64         `json:"duration_seconds,omitempty"`
	QueuePosition   int              `json:"queue_position,omitempty"`
	CacheHitRatio   *float64         `json:"cache_hit_ratio,omitempty"`
	ImageBytes      int64            `json:"image_bytes,omitempty"`
	ImageDeltaBytes *int64           `json:"image_delta_bytes,omitempty"`
	ImageBloat      *BuildImageBloat `json:"image_bloat,omitempty"`
	Node            string           `json:"node,omitempty"`
	RunnerName      string           `json:"runner_name,omitempty"`
	RunnerReason    string           `json:"runner_reason,omitempty"`
	QueueWaitMS     int64            `json:"queue_wait_ms"`
	Platform        string           `json:"platform,omitempty"`
	Error           string           `json:"error,omitempty"`
	Hint            *BuildHint       `json:"hint,omitempty"`
	LogsPath        string           `json:"logs_path"`
	CanCancel       bool             `json:"can_cancel"`
	CanRetry        bool             `json:"can_retry"`
}

// BuildCounts summarises the build center rows.
type BuildCounts struct {
	Queued   int `json:"queued"`
	Running  int `json:"running"`
	Finished int `json:"finished"`
	Failed   int `json:"failed"`
}

// BuildNodeLoad is one node's build slot usage.
type BuildNodeLoad struct {
	Node    string `json:"node"`
	Running int    `json:"running"`
	Waiting int    `json:"waiting"`
	Limit   int    `json:"limit"`
}

// BuildListResource is GET /api/v1/builds.
type BuildListResource struct {
	Rows      []BuildResource `json:"rows"`
	Counts    BuildCounts     `json:"counts"`
	Nodes     []BuildNodeLoad `json:"nodes"`
	Limit     int             `json:"max_concurrent_per_node"`
	Platforms struct {
		Host          string `json:"host"`
		MultiPlatform bool   `json:"multi_platform"`
	} `json:"platforms"`
}

// BuildCacheRecord is one BuildKit cache record.
type BuildCacheRecord struct {
	ID          string     `json:"id"`
	Type        string     `json:"type"`
	Description string     `json:"description"`
	SizeBytes   int64      `json:"size_bytes"`
	InUse       bool       `json:"in_use"`
	UsageCount  int        `json:"usage_count"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
}

// BuildCacheResource is GET /api/v1/builds/cache.
type BuildCacheResource struct {
	Node             string             `json:"node"`
	Supported        bool               `json:"supported"`
	Reason           string             `json:"reason,omitempty"`
	TotalBytes       int64              `json:"total_bytes"`
	InUseBytes       int64              `json:"in_use_bytes"`
	ReclaimableBytes int64              `json:"reclaimable_bytes"`
	RecordCount      int                `json:"record_count"`
	Records          []BuildCacheRecord `json:"records"`
}

// BuildCachePruneRequest is the body of POST /api/v1/builds/cache/prune.
type BuildCachePruneRequest struct {
	Node           string `json:"node"`
	OlderThanHours *int   `json:"older_than_hours,omitempty"`
	Apply          bool   `json:"apply"`
}

// BuildCachePruneResource is the result of a prune preview or run.
type BuildCachePruneResource struct {
	Node           string             `json:"node"`
	Applied        bool               `json:"applied"`
	OlderThanHours int                `json:"older_than_hours"`
	Candidates     []BuildCacheRecord `json:"candidates"`
	CandidateCount int                `json:"candidate_count"`
	WouldFreeBytes int64              `json:"would_free_bytes"`
	FreedBytes     int64              `json:"freed_bytes"`
	RemovedCount   int                `json:"removed_count"`
}

// ListBuilds calls GET /api/v1/builds.
func (c *Client) ListBuilds(ctx context.Context, app, status string, limit int) (BuildListResource, error) {
	q := url.Values{}
	if app != "" {
		q.Set("app", app)
	}
	if status != "" {
		q.Set("status", status)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	return getJSON[BuildListResource](ctx, c, "/api/v1/builds?"+q.Encode())
}

// GetBuild calls GET /api/v1/builds/{id}.
func (c *Client) GetBuild(ctx context.Context, id string) (BuildResource, error) {
	return getJSON[BuildResource](ctx, c, "/api/v1/builds/"+url.PathEscape(id))
}

// CancelBuild calls POST /api/v1/apps/{app}/builds/{id}/cancel.
func (c *Client) CancelBuild(ctx context.Context, app, id string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/builds/"+url.PathEscape(id)+"/cancel", nil, nil)
}

// RetryBuild calls POST /api/v1/apps/{app}/builds/{id}/retry and returns the server's message.
func (c *Client) RetryBuild(ctx context.Context, app, id string) (string, error) {
	var out struct {
		Message string `json:"message"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/builds/"+url.PathEscape(id)+"/retry", nil, &out)
	return out.Message, err
}

// GetBuildCache calls GET /api/v1/builds/cache.
func (c *Client) GetBuildCache(ctx context.Context, node string) (BuildCacheResource, error) {
	return getJSON[BuildCacheResource](ctx, c, "/api/v1/builds/cache?"+url.Values{"node": {node}}.Encode())
}

// PruneBuildCache calls POST /api/v1/builds/cache/prune.
func (c *Client) PruneBuildCache(ctx context.Context, req BuildCachePruneRequest) (BuildCachePruneResource, error) {
	var out BuildCachePruneResource
	err := c.do(ctx, http.MethodPost, "/api/v1/builds/cache/prune", req, &out)
	return out, err
}

// BuildCacheReclaim is one per app quota reclaim in the report.
type BuildCacheReclaim struct {
	App          string    `json:"app"`
	Trigger      string    `json:"trigger"`
	At           time.Time `json:"at"`
	UsageBytes   int64     `json:"usage_bytes"`
	QuotaBytes   int64     `json:"quota_bytes"`
	FreedBytes   int64     `json:"freed_bytes"`
	RemovedCount int       `json:"removed_count"`
	SkippedInUse int       `json:"skipped_in_use"`
	Bounded      bool      `json:"bounded"`
	Skipped      string    `json:"skipped,omitempty"`
	Partial      bool      `json:"partial,omitempty"`
}

// BuildImageBloat is the warning on a build whose image grew past the bloat threshold.
type BuildImageBloat struct {
	PreviousBytes int64   `json:"previous_bytes"`
	GrowthPercent float64 `json:"growth_percent"`
	Layer         string  `json:"layer,omitempty"`
	LayerBytes    int64   `json:"layer_bytes,omitempty"`
}

// BuildCacheQuota is the response of GET /api/v1/builds/cache/quota.
type BuildCacheQuota struct {
	AppQuotaGB        int                 `json:"app_quota_gb"`
	ReclaimMaxRecords int                 `json:"reclaim_max_records"`
	Supported         bool                `json:"supported"`
	Reclaims          []BuildCacheReclaim `json:"reclaims"`
}

// GetBuildCacheQuota calls GET /api/v1/builds/cache/quota.
func (c *Client) GetBuildCacheQuota(ctx context.Context) (BuildCacheQuota, error) {
	return getJSON[BuildCacheQuota](ctx, c, "/api/v1/builds/cache/quota")
}

// ReclaimAppBuildCache calls POST /api/v1/apps/{name}/build-cache/reclaim.
func (c *Client) ReclaimAppBuildCache(ctx context.Context, app string) (BuildCacheReclaim, error) {
	var out BuildCacheReclaim
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(app)+"/build-cache/reclaim", nil, &out)
	return out, err
}

// BuildQueue is GET /api/v1/builds/queue.
type BuildQueue struct {
	State        string     `json:"state"`
	Reason       string     `json:"reason,omitempty"`
	Actor        string     `json:"actor,omitempty"`
	Since        *time.Time `json:"since,omitempty"`
	AutoResumeAt *time.Time `json:"auto_resume_at,omitempty"`
	Drained      bool       `json:"drained"`
	Slots        struct {
		Used  int `json:"used"`
		Total int `json:"total"`
	} `json:"slots"`
	Running []struct {
		DeployID       string  `json:"deploy_id,omitempty"`
		App            string  `json:"app"`
		Node           string  `json:"node,omitempty"`
		Phase          string  `json:"phase"`
		ElapsedSeconds float64 `json:"elapsed_seconds"`
	} `json:"running"`
	Queued []struct {
		DeployID    string  `json:"deploy_id"`
		App         string  `json:"app"`
		Position    int     `json:"position"`
		WaitSeconds float64 `json:"wait_seconds"`
		WaitReason  string  `json:"wait_reason,omitempty"`
	} `json:"queued"`
}

// KillAllBuildsResult is POST /api/v1/builds/kill-all.
type KillAllBuildsResult struct {
	Canceled []KillAllBuildsItem `json:"canceled"`
	Failed   []KillAllBuildsItem `json:"failed"`
	Paused   bool                `json:"paused"`
}

// KillAllBuildsItem is one build kill-all touched.
type KillAllBuildsItem struct {
	DeployID string `json:"deploy_id"`
	App      string `json:"app"`
	Was      string `json:"was"`
	Error    string `json:"error,omitempty"`
}

// GetBuildQueue calls GET /api/v1/builds/queue.
func (c *Client) GetBuildQueue(ctx context.Context) (BuildQueue, error) {
	return getJSON[BuildQueue](ctx, c, "/api/v1/builds/queue")
}

// SetBuildQueue calls POST /api/v1/builds/queue/{pause|resume|drain}.
func (c *Client) SetBuildQueue(ctx context.Context, action, reason string) (BuildQueue, error) {
	var out BuildQueue
	path, err := actionPath("queue", action)
	if err != nil {
		return out, err
	}
	err = c.do(ctx, http.MethodPost, path, map[string]string{"reason": reason}, &out)
	return out, err
}

// KillAllBuilds calls POST /api/v1/builds/kill-all with the token owner's step-up proof.
func (c *Client) KillAllBuilds(ctx context.Context, reason string, pause bool, proof *StepUpProof) (KillAllBuildsResult, error) {
	var out KillAllBuildsResult
	body := map[string]any{"reason": reason, "pause": pause, "step_up": proof}
	err := c.do(ctx, http.MethodPost, "/api/v1/builds/kill-all", body, &out)
	return out, err
}

// BuildRunner is one build-capable node in GET /api/v1/builds/runners.
type BuildRunner struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	Status        string     `json:"status"`
	Health        string     `json:"health"`
	SlotsUsed     int        `json:"slots_used"`
	SlotsTotal    int        `json:"slots_total"`
	Waiting       int        `json:"waiting"`
	ActiveBuilds  int        `json:"active_builds"`
	Load          float64    `json:"load"`
	Pressure      string     `json:"pressure"`
	Architecture  string     `json:"architecture,omitempty"`
	CPUCores      int        `json:"cpu_cores,omitempty"`
	Labels        []string   `json:"labels"`
	LastSeenAt    *time.Time `json:"last_seen_at,omitempty"`
	LastBuildAt   *time.Time `json:"last_build_at,omitempty"`
	LastBuildApp  string     `json:"last_build_app,omitempty"`
	LastBuildStat string     `json:"last_build_status,omitempty"`
	CacheBytes    *int64     `json:"cache_bytes,omitempty"`
	Trust         string     `json:"trust,omitempty"`
	Drivers       []string   `json:"drivers,omitempty"`
	Elastic       bool       `json:"elastic,omitempty"`
	SkipReason    string     `json:"skip_reason,omitempty"`
	// DriverCapabilities lists each driver the runner offers with what it can do.
	DriverCapabilities []BuildRunnerDriver `json:"driver_capabilities,omitempty"`
	DriverSkip         string              `json:"driver_skip,omitempty"`
	Picked             bool                `json:"picked,omitempty"`
}

// BuildRunnerDriver is one driver a runner offers.
type BuildRunnerDriver struct {
	Name         string                   `json:"name"`
	Capabilities DeployDriverCapabilities `json:"capabilities"`
}

// BuildRunners is the GET /api/v1/builds/runners response.
type BuildRunners struct {
	Strategy string        `json:"strategy"`
	Runners  []BuildRunner `json:"runners"`
	// Driver is the effective build.driver setting; PickReason says which runner the placement picks and why.
	Driver     string `json:"driver,omitempty"`
	PickReason string `json:"pick_reason,omitempty"`
}

// GetBuildRunners calls GET /api/v1/builds/runners.
func (c *Client) GetBuildRunners(ctx context.Context) (BuildRunners, error) {
	return getJSON[BuildRunners](ctx, c, "/api/v1/builds/runners")
}

// AppBuildRunner is an app's build placement from /api/v1/apps/{name}/build-runner.
type AppBuildRunner struct {
	App    string   `json:"app"`
	Mode   string   `json:"mode"`
	NodeID string   `json:"node_id"`
	Pinned bool     `json:"pinned"`
	Labels []string `json:"labels"`
}

// SetAppBuildRunnerRequest is the PUT body: mode auto, control_plane or node.
type SetAppBuildRunnerRequest struct {
	Mode   string   `json:"mode"`
	NodeID string   `json:"node_id,omitempty"`
	Pinned bool     `json:"pinned,omitempty"`
	Labels []string `json:"labels,omitempty"`
}

// GetAppBuildRunner calls GET /api/v1/apps/{name}/build-runner.
func (c *Client) GetAppBuildRunner(ctx context.Context, app string) (AppBuildRunner, error) {
	return getJSON[AppBuildRunner](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/build-runner")
}

// SetAppBuildRunner calls PUT /api/v1/apps/{name}/build-runner.
func (c *Client) SetAppBuildRunner(ctx context.Context, app string, req SetAppBuildRunnerRequest) (AppBuildRunner, error) {
	var out AppBuildRunner
	err := c.do(ctx, http.MethodPut, "/api/v1/apps/"+url.PathEscape(app)+"/build-runner", req, &out)
	return out, err
}

// BuildRecordResource mirrors GET /api/v1/builds/{id}/record.
type BuildRecordResource struct {
	ID        string          `json:"id"`
	BuildID   string          `json:"build_id"`
	App       string          `json:"app"`
	Claims    json.RawMessage `json:"claims"`
	Signature string          `json:"signature"`
	KeyID     string          `json:"key_id"`
	CreatedAt time.Time       `json:"created_at"`
}

// GetBuildRecord calls GET /api/v1/builds/{id}/record.
func (c *Client) GetBuildRecord(ctx context.Context, id string) (BuildRecordResource, error) {
	return getJSON[BuildRecordResource](ctx, c, "/api/v1/builds/"+url.PathEscape(id)+"/record")
}
