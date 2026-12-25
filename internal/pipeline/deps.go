package pipeline

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Store is the persistence surface the Engine needs. *store.DB satisfies it.
type Store interface {
	GetPipeline(ctx context.Context, id string) (store.Pipeline, error)
	ListPipelines(ctx context.Context, app string) ([]store.Pipeline, error)
	CreatePipelineRun(ctx context.Context, r store.PipelineRun) (store.PipelineRun, error)
	GetPipelineRun(ctx context.Context, id string) (store.PipelineRun, error)
	ListActivePipelineRuns(ctx context.Context) ([]store.PipelineRun, error)
	ListPipelineRunsInGroup(ctx context.Context, group string) ([]store.PipelineRun, error)
	SetPipelineRunStatus(ctx context.Context, id, status, reason string, started, finished *time.Time) error
	RequestPipelineRunCancel(ctx context.Context, id string) error
	CreatePipelineJobs(ctx context.Context, jobs []store.PipelineJob) error
	ListPipelineJobs(ctx context.Context, runID string) ([]store.PipelineJob, error)
	SetPipelineJobStatus(ctx context.Context, id, status, reason, nodeID string, attempt int, started, finished *time.Time) error
	SetPipelineJobMainPhase(ctx context.Context, id, status, reason string) error
	SetPipelineJobOutputs(ctx context.Context, id, outputsJSON string) error
	SetPipelineStepStatus(ctx context.Context, jobID string, idx int, status, reason string, exitCode *int, attempt int, started, finished *time.Time) error
	AppendPipelineLogs(ctx context.Context, lines []store.PipelineLogLine) error
	CreatePipelineApproval(ctx context.Context, a store.PipelineApproval) error
	ListPipelineApprovals(ctx context.Context, runID string) ([]store.PipelineApproval, error)
	PrunePipelineRuns(ctx context.Context, keep int) (int64, error)
	AddPipelineTriggerLog(ctx context.Context, e store.PipelineTriggerLog) error
	DecidePipelineRunHold(ctx context.Context, id string, approved bool, by string, now time.Time) (bool, error)
	LastAlertPipelineRunAt(ctx context.Context, pipelineID, ruleID string) (time.Time, bool, error)
}

// Runtime is the slice of docker.Runtime a job needs, so tests can fake it
// and remote nodes work through the same interface as the local daemon.
type Runtime interface {
	Create(ctx context.Context, spec docker.ContainerSpec) (string, error)
	Start(ctx context.Context, id string) error
	Remove(ctx context.Context, id string, force bool) error
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
	EnsureVolume(ctx context.Context, name string) error
	ExecWithInput(ctx context.Context, containerID string, cmd []string, stdin io.Reader) (io.ReadCloser, error)
	docker.ArchiveRuntime
}

// VolumeRemover is an optional Runtime capability used for best-effort
// workspace cleanup; runtimes without it leave volumes for the volume prune.
type VolumeRemover interface {
	RemoveVolume(ctx context.Context, name string) error
}

// RuntimeResolver returns the runtime for a node ID ("" means the local node).
type RuntimeResolver func(nodeID string) (Runtime, error)

// SecretResolver reads an app's secret value. *secrets.Manager satisfies it.
type SecretResolver interface {
	Resolve(ctx context.Context, app, key string) (string, error)
}

// ProjectEnvReader reads a project's shared env for its project pipelines.
type ProjectEnvReader interface {
	ListProjectEnvVars(ctx context.Context, projectID string) (map[string]string, error)
	ListProjectSecretEnvKeys(ctx context.Context, projectID string) ([]string, error)
}

// ErrNoRepo is returned by Source when an app has no connected repository.
var ErrNoRepo = errors.New("pipeline: app has no connected repository")

// OIDCTokenRequest is what a job's `oidc: {audience: ...}` config asks
// OIDCIssuer to mint a token for.
type OIDCTokenRequest struct {
	Audience   string
	Subject    string
	Repo       string
	Ref        string
	PipelineID string
}

// OIDCIssuer mints a short-lived signed token for a job that opts in via
// `oidc: {audience: ...}` (Job.OIDC), for cloud OIDC federation (AWS IAM,
// GCP workload identity, Vault JWT auth) without a long-lived credential.
// Optional: nil means a job requesting oidc fails with a clear per-job
// error rather than silently getting no token. internal/oidc.Manager's
// IssueToken satisfies this once its request/response types are adapted
// by the caller (cmd/levelrail/pipelines.go), keeping this package
// unaware of internal/oidc entirely, the same "translation is the
// caller's job" shape RunEnv above already establishes.
type OIDCIssuer func(ctx context.Context, req OIDCTokenRequest) (string, error)

// Source resolves the repository a job checks out.
type Source interface {
	RepoInfo(ctx context.Context, app string) (url, token string, err error)
}

// BuildRequest is one image build for the build step.
type BuildRequest struct {
	App        string
	Ref        string
	SHA        string
	Type       string
	Context    string
	Dockerfile string
	Image      string
	Tag        string
	// PullRequest marks a build of pull request code, which may not build on images of this server.
	PullRequest bool
	// AddFiles, when set, copies files made by earlier steps over the cloned source in dir.
	AddFiles func(ctx context.Context, dir string) error
}

// DeployRequest is one deploy of an existing service to an image.
type DeployRequest struct {
	Service  string
	Image    string
	Strategy string
	Wait     time.Duration
}

// Actions are the control-plane primitives non-container steps call. They
// wrap the existing build and deploy code; the Engine never reconciles.
type Actions interface {
	Build(ctx context.Context, req BuildRequest, log func(line string)) (image string, err error)
	Deploy(ctx context.Context, req DeployRequest, log func(line string)) error
	Promote(ctx context.Context, from, to string, log func(line string)) (image string, err error)
	Rollback(ctx context.Context, service string, log func(line string)) (image string, err error)
	Notify(ctx context.Context, app string, succeeded bool, message string) error
	// NotifyChannel sends to one channel, after checking that the pipeline owner may use it.
	NotifyChannel(ctx context.Context, owner, channel string, succeeded bool, message string) error
}

// Config wires an Engine. Zero limits fall back to the defaults below;
// cmd wiring overrides them from environment variables.
type Config struct {
	Store   Store
	Runtime RuntimeResolver
	Actions Actions
	// Ops backs the backup, run-job and release steps; nil makes them fail clearly.
	Ops     OpsActions
	Secrets SecretResolver
	// ProjectEnv is nil where project pipelines cannot read project env.
	ProjectEnv ProjectEnvReader
	Source     Source
	// RunEnv returns extra environment variables for a run's steps, for
	// example the preview environment a pull request run belongs to. Optional.
	RunEnv func(ctx context.Context, run store.PipelineRun) map[string]string
	// EnvironmentProtected reports whether a job's environment needs approval before it runs.
	// Nil, or an environment the project does not have, counts as protected.
	EnvironmentProtected func(ctx context.Context, app, environment string) (protected, found bool)
	// ForkOnControlPlane lets fork pull request runs use the control plane; nil refuses.
	ForkOnControlPlane func(ctx context.Context) bool
	// IsLocalNode reports whether a node ID is the control plane's own host.
	IsLocalNode func(nodeID string) bool
	// CacheVolumeLimit is the byte cap on job cache volumes; 0 or nil means no cap.
	CacheVolumeLimit func(ctx context.Context) int64
	// RestrictedPidsLimit caps processes in isolated jobs; nil uses the default.
	RestrictedPidsLimit func(ctx context.Context) int64
	// Services runs job service containers on the local daemon; nil refuses them there.
	Services ServiceRuntime
	// NodeServices returns the service runtime of another connected server; nil keeps services on the control plane.
	NodeServices func(nodeID string) (ServiceRuntime, error)
	// ServiceNodes lists the connected servers swept for services left behind.
	ServiceNodes func(ctx context.Context) []string
	// ServiceReapTimeout, when set, reads the longest one server's sweep may take live.
	ServiceReapTimeout func(ctx context.Context) time.Duration
	// ServiceHealthTimeout, when set, reads the longest wait for one service live.
	ServiceHealthTimeout func(ctx context.Context) time.Duration
	// MaxParallel, when set, reads the most shards one job may declare; nil uses DefaultMaxParallel.
	MaxParallel func(ctx context.Context) int
	// MaxChainDepth, when set, reads how many pipelines may start one another in a row.
	MaxChainDepth func(ctx context.Context) int
	// AlertCooldown, when set, reads the shortest gap between runs one alert rule may start.
	AlertCooldown func(ctx context.Context) time.Duration
	// ServiceLimits, when set, reads the service caps live; nil uses DefaultServiceLimits.
	ServiceLimits func(ctx context.Context) ServiceLimits
	// InstanceID marks service objects as this control plane's, so leftovers of pruned runs can be removed.
	InstanceID string
	// OIDCIssuer mints a job's oidc token; nil means opting a job into
	// oidc fails with a clear error rather than silently getting none.
	OIDCIssuer OIDCIssuer
	// OIDCRequestURL is the base URL for the runtime "request a token
	// for this audience" endpoint (Engine.OIDCTokenRequestHandler),
	// reachable from inside a job's own container, never externally.
	// Empty means a job that lists more than one oidc.audiences entry
	// fails with a clear error instead of getting an unreachable URL.
	OIDCRequestURL string
	Logger         *slog.Logger
	Now            func() time.Time
	NewID          func() string

	// NamePrefix namespaces containers and volumes (the brand short name).
	NamePrefix string
	// GitImage runs the checkout; it needs a POSIX shell and git.
	GitImage        string
	MaxParallelJobs int
	MaxLogLines     int
	StepTimeout     time.Duration
	// FinallyTimeout is the most a job's finally block may take, and its default.
	FinallyTimeout time.Duration
	// FinallyLimit, when set, reads that maximum live instead.
	FinallyLimit func(ctx context.Context) time.Duration
	// TestReportLimits, when set, reads the test report caps live.
	TestReportLimits func(ctx context.Context) TestReportLimits
	JobTimeout       time.Duration
	ApprovalTimeout  time.Duration
	KeepRuns         int
	// MaxInputBytes caps one run parameter value.
	MaxInputBytes int

	// Placer chooses a node for jobs that name none; nil keeps them on the control plane.
	Placer Placer
	// QueueOrder, when set, orders the active runs each tick so contended nodes go fairly. Nil keeps oldest first.
	QueueOrder func(ctx context.Context, runs []store.PipelineRun) []store.PipelineRun
	// NodePool, when set, refuses a node whose pool does not fit the run's trust.
	NodePool func(ctx context.Context, nodeID string, isolated bool) error

	// Artifacts stores job artifact archives on disk. Nil means a job that
	// declares artifacts fails with a clear error instead of dropping them.
	Artifacts *ArtifactStore

	// StepCache stores opt-in step cache entries; StepCacheLimits returns the
	// live size and age bounds. Either nil turns the step cache off.
	StepCache       StepCache
	StepCacheLimits func(ctx context.Context) StepCacheLimits

	// Reporter, when set, posts run state to the git forge as a commit
	// status. ReportTimeout bounds each post.
	Reporter StatusReporter
	// Progress, when set, is told that a run may have changed; it must not block.
	Progress      func(runID string)
	ReportTimeout time.Duration
}

const (
	defaultGitImage        = "alpine/git"
	defaultMaxParallelJobs = 4
	defaultMaxLogLines     = 50000
	defaultStepTimeout     = 30 * time.Minute
	defaultJobTimeout      = time.Hour
	defaultFinallyTimeout  = 10 * time.Minute
	defaultApprovalTimeout = 72 * time.Hour
	defaultKeepRuns        = 100
	defaultMaxInputBytes   = 4096
)

func (c *Config) applyDefaults() {
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.NewID == nil {
		c.NewID = randomID
	}
	if c.NamePrefix == "" {
		c.NamePrefix = "pl"
	}
	if c.ReportTimeout <= 0 {
		c.ReportTimeout = defaultReportTimeout
	}
	if c.GitImage == "" {
		c.GitImage = defaultGitImage
	}
	if c.MaxParallelJobs <= 0 {
		c.MaxParallelJobs = defaultMaxParallelJobs
	}
	if c.MaxLogLines <= 0 {
		c.MaxLogLines = defaultMaxLogLines
	}
	if c.StepTimeout <= 0 {
		c.StepTimeout = defaultStepTimeout
	}
	if c.FinallyTimeout <= 0 {
		c.FinallyTimeout = defaultFinallyTimeout
	}
	if c.JobTimeout <= 0 {
		c.JobTimeout = defaultJobTimeout
	}
	if c.ApprovalTimeout <= 0 {
		c.ApprovalTimeout = defaultApprovalTimeout
	}
	if c.KeepRuns <= 0 {
		c.KeepRuns = defaultKeepRuns
	}
	if c.MaxInputBytes <= 0 {
		c.MaxInputBytes = defaultMaxInputBytes
	}
}
