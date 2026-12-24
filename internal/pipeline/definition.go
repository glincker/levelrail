// Package pipeline is a user-defined CI/CD layer on top of the existing
// build and deploy primitives. A pipeline is a YAML file describing
// triggers, jobs, and steps; the Engine drives runs level-triggered from
// persisted state and never touches the reconciler directly.
package pipeline

import (
	"bytes"
	"errors"
	"fmt"
	"time"

	"gopkg.in/yaml.v3"
)

// SchemaVersion is the only pipeline file version this package accepts.
const SchemaVersion = 1

// Step kinds, the values of a step's `uses` field. A step with a `run`
// script is kind "run".
const (
	KindRun              = "run"
	KindTest             = "test"
	KindBuild            = "build"
	KindDeploy           = "deploy"
	KindPromote          = "promote"
	KindRollback         = "rollback"
	KindNotify           = "notify"
	KindApproval         = "approval"
	KindArtifactUpload   = "artifact-upload"
	KindArtifactDownload = "artifact-download"
	KindBackup           = "backup"
	KindRunJob           = "run-job"
	KindRelease          = "release"
	TemplatePrefix       = "template/"
)

// Trigger kinds recorded on a run.
const (
	TriggerPush        = "push"
	TriggerPullRequest = "pull_request"
	TriggerTag         = "tag"
	TriggerMergeGroup  = "merge_group"
	TriggerManual      = "manual"
	TriggerSchedule    = "schedule"
	TriggerAPI         = "api"
	TriggerWebhook     = "webhook"
	TriggerPipeline    = "pipeline"
	TriggerAlert       = "alert"
	TriggerCertRenewed = "cert_renewed"
)

// Duration is a time.Duration that unmarshals from a Go duration string.
type Duration time.Duration

// UnmarshalYAML parses values like "30s" or "1h30m".
func (d *Duration) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q", s)
	}
	*d = Duration(v)
	return nil
}

// MarshalYAML renders the duration in Go duration syntax.
func (d Duration) MarshalYAML() (any, error) { return time.Duration(d).String(), nil }

// StringList unmarshals either a single string or a list of strings.
type StringList []string

// UnmarshalYAML accepts a scalar or a sequence.
func (l *StringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		var s string
		if err := n.Decode(&s); err != nil {
			return err
		}
		*l = StringList{s}
		return nil
	}
	var out []string
	if err := n.Decode(&out); err != nil {
		return err
	}
	*l = out
	return nil
}

// Definition is a parsed pipeline file.
type Definition struct {
	Version int      `yaml:"version" json:"version"`
	Name    string   `yaml:"name" json:"name"`
	On      Triggers `yaml:"on" json:"on"`
	Stages  []string `yaml:"stages,omitempty" json:"stages,omitempty"`
	// Parameters declares the values a manual run, API call, or webhook may set.
	Parameters  []Parameter       `yaml:"parameters,omitempty" json:"parameters,omitempty"`
	Env         map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	Concurrency *Concurrency      `yaml:"concurrency,omitempty" json:"concurrency,omitempty"`
	// ReportStatus posts run state back to the forge as a commit status.
	// Nil means on, when the app has provider credentials.
	ReportStatus *bool               `yaml:"report_status,omitempty" json:"report_status,omitempty"`
	Timeout      Duration            `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Templates    map[string]Template `yaml:"templates,omitempty" json:"templates,omitempty"`
	Jobs         map[string]*Job     `yaml:"jobs" json:"jobs"`
	// JobOrder is the order jobs appear in the file, kept for stable display.
	JobOrder []string `yaml:"-" json:"job_order"`
}

// Triggers lists what starts a run. A nil field means that trigger is off.
type Triggers struct {
	Push        *RefTrigger        `yaml:"push,omitempty" json:"push,omitempty"`
	PullRequest *PRTrigger         `yaml:"pull_request,omitempty" json:"pull_request,omitempty"`
	Tag         *TagTrigger        `yaml:"tag,omitempty" json:"tag,omitempty"`
	MergeGroup  *MergeGroupTrigger `yaml:"merge_group,omitempty" json:"merge_group,omitempty"`
	Manual      *ManualTrigger     `yaml:"manual,omitempty" json:"manual,omitempty"`
	Schedule    []string           `yaml:"schedule,omitempty" json:"schedule,omitempty"`
	API         bool               `yaml:"api,omitempty" json:"api,omitempty"`
	// Webhook accepts runs from the pipeline's inbound webhook trigger.
	Webhook *WebhookTrigger `yaml:"webhook,omitempty" json:"webhook,omitempty"`
	// Pipeline starts a run when another pipeline of the same owner finishes.
	Pipeline *UpstreamTrigger `yaml:"pipeline,omitempty" json:"pipeline,omitempty"`
	// Alert starts a run when a named alert rule starts firing.
	Alert *AlertTrigger `yaml:"alert,omitempty" json:"alert,omitempty"`
	// CertRenewed starts a run when a host gets a new certificate.
	CertRenewed *CertRenewedTrigger `yaml:"cert_renewed,omitempty" json:"cert_renewed,omitempty"`
}

// CertRenewedTrigger limits the renewed hosts that start a run; empty means any.
type CertRenewedTrigger struct {
	Hosts StringList `yaml:"hosts,omitempty" json:"hosts,omitempty"`
}

// AlertTrigger names the alert rules that start a run.
type AlertTrigger struct {
	Rules StringList `yaml:"rules" json:"rules"`
	// Severity limits the trigger to rules of these severities; empty means any.
	Severity StringList `yaml:"severity,omitempty" json:"severity,omitempty"`
}

// UpstreamTrigger names the upstream pipelines and the results that start a run.
type UpstreamTrigger struct {
	Pipelines StringList `yaml:"pipelines" json:"pipelines"`
	// Status is succeeded (the default), failed, or both.
	Status StringList `yaml:"status,omitempty" json:"status,omitempty"`
}

// WebhookTrigger opts the pipeline into inbound webhook runs. The URL token
// and signature mode are managed through the API, not the file. Branches and
// Tags filter GitHub, GitLab and Gitea push events by the ref they moved.
type WebhookTrigger struct {
	Branches StringList `yaml:"branches,omitempty" json:"branches,omitempty"`
	Tags     StringList `yaml:"tags,omitempty" json:"tags,omitempty"`
}

// MergeGroupTrigger filters merge queue events by the branch they merge into.
type MergeGroupTrigger struct {
	Branches StringList `yaml:"branches,omitempty" json:"branches,omitempty"`
}

// RefTrigger filters push events by branch glob and by the paths the
// commits changed.
type RefTrigger struct {
	Branches    StringList `yaml:"branches,omitempty" json:"branches,omitempty"`
	Paths       StringList `yaml:"paths,omitempty" json:"paths,omitempty"`
	PathsIgnore StringList `yaml:"paths_ignore,omitempty" json:"paths_ignore,omitempty"`
}

// ReportsStatus reports whether run state is posted back to the forge.
func (d *Definition) ReportsStatus() bool { return d.ReportStatus == nil || *d.ReportStatus }

// Fork policies for pull requests whose source is another repository.
const (
	ForksBlock   = "block"
	ForksApprove = "approve"
	ForksAllow   = "allow"
)

// PRTrigger filters pull request events by target branch glob and sets
// what happens to a pull request from a fork.
type PRTrigger struct {
	Branches StringList `yaml:"branches,omitempty" json:"branches,omitempty"`
	// Types limits which pull request actions start a run: opened,
	// reopened, synchronize. Empty means all three.
	Types       StringList `yaml:"types,omitempty" json:"types,omitempty"`
	Paths       StringList `yaml:"paths,omitempty" json:"paths,omitempty"`
	PathsIgnore StringList `yaml:"paths_ignore,omitempty" json:"paths_ignore,omitempty"`
	// Forks is block (the default), approve (hold the run until an
	// approver releases it), or allow.
	Forks string `yaml:"forks,omitempty" json:"forks,omitempty"`
	// Secrets is all (the default for same repository pull requests) or none.
	// Fork pull requests never get secrets.
	Secrets string `yaml:"secrets,omitempty" json:"secrets,omitempty"`
}

// ForkPolicy returns the effective fork policy, defaulting to block.
func (t *PRTrigger) ForkPolicy() string {
	if t == nil || t.Forks == "" {
		return ForksBlock
	}
	return t.Forks
}

// TagTrigger filters tag pushes by glob.
type TagTrigger struct {
	Patterns StringList `yaml:"patterns,omitempty" json:"patterns,omitempty"`
}

// ManualTrigger declares the inputs a manual run prompts for.
type ManualTrigger struct {
	Inputs map[string]Input `yaml:"inputs,omitempty" json:"inputs,omitempty"`
}

// Input is one manual-run parameter.
type Input struct {
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Default     string `yaml:"default,omitempty" json:"default,omitempty"`
	Required    bool   `yaml:"required,omitempty" json:"required,omitempty"`
	Type        string `yaml:"type,omitempty" json:"type,omitempty"`
	// Choices lists the allowed values of a choice input; Options is the
	// older spelling of the same field.
	Choices []string `yaml:"choices,omitempty" json:"choices,omitempty"`
	Options []string `yaml:"options,omitempty" json:"options,omitempty"`
}

// Concurrency serializes runs sharing a group; CancelInProgress cancels the
// older active runs in the group instead of queueing behind them.
type Concurrency struct {
	Group            string `yaml:"group" json:"group"`
	CancelInProgress bool   `yaml:"cancel_in_progress,omitempty" json:"cancel_in_progress,omitempty"`
}

// Template is a reusable list of steps invoked with `uses: template/<name>`.
// Parameters are referenced as ${{ inputs.<param> }} inside the steps.
type Template struct {
	Params []string `yaml:"params,omitempty" json:"params,omitempty"`
	Steps  []Step   `yaml:"steps" json:"steps"`
}

// Matrix expands a job into one instance per combination of Vars.
type Matrix struct {
	Vars    map[string]StringList `yaml:",inline" json:"vars,omitempty"`
	Include []map[string]string   `yaml:"include,omitempty" json:"include,omitempty"`
	Exclude []map[string]string   `yaml:"exclude,omitempty" json:"exclude,omitempty"`
	// FailFast skips the instances not yet started once one instance fails.
	FailFast bool `yaml:"fail_fast,omitempty" json:"fail_fast,omitempty"`
	// MaxParallel caps how many instances of the job run at once; 0 means no cap.
	MaxParallel int `yaml:"max_parallel,omitempty" json:"max_parallel,omitempty"`
}

// Resources caps a job container. Memory uses Kubernetes-style suffixes.
type Resources struct {
	Memory string  `yaml:"memory,omitempty" json:"memory,omitempty"`
	CPU    float64 `yaml:"cpu,omitempty" json:"cpu,omitempty"`
}

// CacheSpec mounts a persistent named volume at Path. Runs sharing a Key
// share the volume.
type CacheSpec struct {
	Key  string `yaml:"key" json:"key"`
	Path string `yaml:"path" json:"path"`
}

// OIDCRequest opts a job into minted OIDC tokens for cloud provider
// federation (AWS IAM, GCP workload identity, Vault JWT auth) without a
// long-lived credential. See docs/pipelines-oidc.md.
type OIDCRequest struct {
	// Audience is the token's "aud" claim, the value the cloud
	// provider's trust policy expects (e.g. "sts.amazonaws.com").
	// Pre-minted at job start and injected as PIPELINE_OIDC_TOKEN.
	Audience string `yaml:"audience,omitempty" json:"audience,omitempty"`
	// Audiences lists every additional audience this job may request a
	// token for at runtime, one at a time, via PIPELINE_OIDC_REQUEST_URL
	// (Audience is always implicitly allowed too). A job that needs
	// tokens for more than one audience in the same run (e.g. one step
	// calling AWS, another GCP) uses this instead of pre-minting every
	// combination up front.
	Audiences []string `yaml:"audiences,omitempty" json:"audiences,omitempty"`
}

// Service is a throwaway container a job's steps reach by Name on a private network.
type Service struct {
	Name    string            `yaml:"name" json:"name"`
	Image   string            `yaml:"image" json:"image"`
	Env     map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	Command []string          `yaml:"command,omitempty" json:"command,omitempty"`
	Health  *ServiceHealth    `yaml:"health,omitempty" json:"health,omitempty"`
}

// ServiceHealth is a shell command run inside the service until it exits zero.
type ServiceHealth struct {
	Command  string   `yaml:"command" json:"command"`
	Interval Duration `yaml:"interval,omitempty" json:"interval,omitempty"`
	// Timeout can only shorten the pipelines.service_health_timeout setting.
	Timeout Duration `yaml:"timeout,omitempty" json:"timeout,omitempty"`
}

// Job is a group of steps run in one container on one node.
type Job struct {
	Name  string     `yaml:"name,omitempty" json:"name,omitempty"`
	Stage string     `yaml:"stage,omitempty" json:"stage,omitempty"`
	Needs StringList `yaml:"needs,omitempty" json:"needs,omitempty"`
	If    string     `yaml:"if,omitempty" json:"if,omitempty"`
	Image string     `yaml:"image,omitempty" json:"image,omitempty"`
	Node  string     `yaml:"node,omitempty" json:"node,omitempty"`
	// Environment names the project environment the job deploys to. A protected
	// one holds the job for approval first, and secrets then reach only the steps that name them.
	Environment string `yaml:"environment,omitempty" json:"environment,omitempty"`
	// RunsOn lists node labels ("key" or "key=value") a job without node requires.
	RunsOn StringList        `yaml:"runs_on,omitempty" json:"runs_on,omitempty"`
	Env    map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	Matrix *Matrix           `yaml:"matrix,omitempty" json:"matrix,omitempty"`
	// Parallel runs the job as this many shards, told apart by CI_NODE_INDEX and CI_NODE_TOTAL.
	Parallel        int          `yaml:"parallel,omitempty" json:"parallel,omitempty"`
	TestSplit       *TestSplit   `yaml:"test_split,omitempty" json:"test_split,omitempty"`
	Resources       *Resources   `yaml:"resources,omitempty" json:"resources,omitempty"`
	Timeout         Duration     `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Retries         int          `yaml:"retries,omitempty" json:"retries,omitempty"`
	ContinueOnError bool         `yaml:"continue_on_error,omitempty" json:"continue_on_error,omitempty"`
	Checkout        *bool        `yaml:"checkout,omitempty" json:"checkout,omitempty"`
	Cache           []CacheSpec  `yaml:"cache,omitempty" json:"cache,omitempty"`
	OIDC            *OIDCRequest `yaml:"oidc,omitempty" json:"oidc,omitempty"`
	// Artifacts lists workspace paths stored when the job succeeds and
	// restored into the workspace of every job that needs this one.
	Artifacts StringList `yaml:"artifacts,omitempty" json:"artifacts,omitempty"`
	// Services start before the job's container steps and are removed with the job.
	Services []Service `yaml:"services,omitempty" json:"services,omitempty"`
	// Reports lists test report files read after the job, whatever its result.
	Reports []ReportSpec `yaml:"reports,omitempty" json:"reports,omitempty"`
	Steps   []Step       `yaml:"steps" json:"steps"`
	// Finally steps run after the steps above, whatever their result, within FinallyTimeout.
	Finally        []Step   `yaml:"finally,omitempty" json:"finally,omitempty"`
	FinallyTimeout Duration `yaml:"finally_timeout,omitempty" json:"finally_timeout,omitempty"`
}

// AllSteps lists a job's steps followed by its finally steps.
func (j *Job) AllSteps() []Step {
	return append(append([]Step(nil), j.Steps...), j.Finally...)
}

// Step is one unit of work. Exactly one of Run or Uses is set.
type Step struct {
	ID              string            `yaml:"id,omitempty" json:"id,omitempty"`
	Name            string            `yaml:"name,omitempty" json:"name,omitempty"`
	Run             string            `yaml:"run,omitempty" json:"run,omitempty"`
	Uses            string            `yaml:"uses,omitempty" json:"uses,omitempty"`
	With            map[string]string `yaml:"with,omitempty" json:"with,omitempty"`
	Env             map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
	Secrets         []string          `yaml:"secrets,omitempty" json:"secrets,omitempty"`
	If              string            `yaml:"if,omitempty" json:"if,omitempty"`
	Timeout         Duration          `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	Retries         int               `yaml:"retries,omitempty" json:"retries,omitempty"`
	ContinueOnError bool              `yaml:"continue_on_error,omitempty" json:"continue_on_error,omitempty"`
	// Cache opts the step into the content-addressed step cache.
	Cache *StepCacheSpec `yaml:"cache,omitempty" json:"cache,omitempty"`
}

// StepCacheSpec declares what a step restores and saves. Paths are workspace
// paths stored after success. Files are hashed into the key. RestoreKeys name
// other Key values whose newest entry is restored when no exact entry exists.
type StepCacheSpec struct {
	Paths       StringList `yaml:"paths" json:"paths"`
	Files       StringList `yaml:"files,omitempty" json:"files,omitempty"`
	Key         string     `yaml:"key,omitempty" json:"key,omitempty"`
	RestoreKeys StringList `yaml:"restore_keys,omitempty" json:"restore_keys,omitempty"`
}

// Kind returns the step's kind, KindRun for a script step.
func (s Step) Kind() string {
	if s.Run != "" || s.Uses == "" {
		return KindRun
	}
	return s.Uses
}

// DisplayName is the step's name, falling back to its kind or script.
func (s Step) DisplayName() string {
	if s.Name != "" {
		return s.Name
	}
	if s.Run != "" {
		return firstLine(s.Run, 60)
	}
	return s.Uses
}

func firstLine(s string, limit int) string {
	for i, r := range s {
		if r == '\n' {
			s = s[:i]
			break
		}
	}
	if len(s) > limit {
		return s[:limit] + "..."
	}
	return s
}

// NeedsContainer reports whether the step executes inside the job container.
func (s Step) NeedsContainer() bool {
	switch s.Kind() {
	case KindRun, KindTest, KindArtifactUpload, KindArtifactDownload:
		return true
	case KindBuild:
		// The files come out of the job container, so it must exist first.
		return s.With["files"] != ""
	}
	return false
}

// Parse decodes YAML into a Definition and expands step templates. It does
// not validate; call Validate for structural and semantic checks.
func Parse(data []byte) (*Definition, error) {
	var def Definition
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&def); err != nil {
		return nil, fmt.Errorf("pipeline: parse yaml: %w", err)
	}
	var order struct {
		Jobs yaml.Node `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &order); err == nil {
		for i := 0; i+1 < len(order.Jobs.Content); i += 2 {
			def.JobOrder = append(def.JobOrder, order.Jobs.Content[i].Value)
		}
	}
	if len(def.Jobs) == 0 {
		return nil, errors.New("pipeline: no jobs defined")
	}
	if err := expandTemplates(&def); err != nil {
		return nil, err
	}
	return &def, nil
}
