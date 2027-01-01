package apiclient

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/envrules"
	"github.com/glincker/levelrail/internal/iac"
)

// ServiceResources mirrors internal/api's appResource.Resources field
// (internal/api/apps.go), which is itself store.DesiredService's own
// JSON encoding: bytes and nanoseconds, not app.yaml's human-friendly
// "512Mi"/"5s" strings. Redeclared here, not imported from internal/store
// or internal/api, so this package depends only on the documented wire
// contract, never on the control plane's internal Go types. ServiceProbe
// and ServiceHealth below share that same reasoning.
type ServiceResources struct {
	MemoryBytes     int64  `json:"memory_bytes,omitempty"`
	NanoCPUs        int64  `json:"nano_cpus,omitempty"`
	SwapMemoryBytes int64  `json:"swap_memory_bytes,omitempty"`
	CPUSetCPUs      string `json:"cpuset_cpus,omitempty"`
	// IOReadBps and IOWriteBps cap disk throughput in bytes per second; NetMbit caps bandwidth. 0 is unlimited.
	IOReadBps  int64 `json:"io_read_bps,omitempty"`
	IOWriteBps int64 `json:"io_write_bps,omitempty"`
	NetMbit    int64 `json:"net_mbit,omitempty"`
	// ReadOnlyRootfs is the per-app read-only root choice; nil inherits.
	ReadOnlyRootfs *bool `json:"read_only_rootfs,omitempty"`
	// The block is replaced whole on a write, so every server field has to round trip.
	RequestMemoryBytes int64       `json:"request_memory_bytes,omitempty"`
	RequestNanoCPUs    int64       `json:"request_nano_cpus,omitempty"`
	GPU                *ServiceGPU `json:"gpu,omitempty"`
	ShmSizeBytes       int64       `json:"shm_size_bytes,omitempty"`
}

// ServiceGPU is a GPU request: Count -1 means every GPU, DeviceIDs take precedence over Count.
type ServiceGPU struct {
	Count     int      `json:"count,omitempty"`
	DeviceIDs []string `json:"device_ids,omitempty"`
}

// ServiceProbe mirrors one of AppResource.Health's two probes (readiness
// or liveness).
type ServiceProbe struct {
	Port            int               `json:"port,omitempty"`
	Path            string            `json:"path"`
	Scheme          string            `json:"scheme,omitempty"`
	Host            string            `json:"host,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	TLSSkipVerify   bool              `json:"tls_skip_verify,omitempty"`
	FollowRedirects *bool             `json:"follow_redirects,omitempty"`
	ExpectedStatus  string            `json:"expected_status,omitempty"`
	Exec            []string          `json:"exec,omitempty"`
	TCP             bool              `json:"tcp,omitempty"`
	Interval        int64             `json:"interval,omitempty"`
	Timeout         int64             `json:"timeout,omitempty"`
	Failures        int               `json:"failures,omitempty"`
}

// ServiceHealth mirrors internal/api's appResource.Health field.
type ServiceHealth struct {
	Readiness    *ServiceProbe `json:"readiness,omitempty"`
	Liveness     *ServiceProbe `json:"liveness,omitempty"`
	Startup      *ServiceProbe `json:"startup,omitempty"`
	ReadyTimeout int64         `json:"ready_timeout,omitempty"`
	Restart      string        `json:"restart,omitempty"`
}

// ServiceHooks mirrors internal/api's appResource.Hooks field
// (store.ServiceHooks' JSON encoding).
type ServiceHooks struct {
	PreDeploy  string `json:"pre_deploy,omitempty"`
	PostDeploy string `json:"post_deploy,omitempty"`
}

// AppListSummary is the compact card data on GET /api/v1/apps. The server uses this same
// struct, so the API, OpenAPI and CLI share one definition. Absent fields were not collected.
type AppListSummary struct {
	// Ready is "true", "false" or "unknown", from the Ready condition.
	Ready        string     `json:"ready,omitempty"`
	LastDeployAt *time.Time `json:"last_deploy_at,omitempty"`
	Replicas     int        `json:"replicas,omitempty"`
	Jobs         int        `json:"jobs,omitempty"`
	NextRunAt    *time.Time `json:"next_run_at,omitempty"`
	LastRunAt    *time.Time `json:"last_run_at,omitempty"`
	LastRunState string     `json:"last_run_status,omitempty"`
	// Restarts is Docker's restart count summed over replicas, read live through a bounded cache.
	Restarts *int `json:"restarts,omitempty"`
	// RestartsIncreasing is true when Restarts grew since the previous cached read.
	RestartsIncreasing bool `json:"restarts_increasing,omitempty"`
	// DBSizeBytes is the database size for database apps Levelrail runs.
	DBSizeBytes *int64 `json:"db_size_bytes,omitempty"`
	// Rollout is "updating" while a new release starts and the previous one still serves.
	Rollout string `json:"rollout,omitempty"`
}

// AppTarget is where a cluster app runs; Kind is kubernetes.
type AppTarget struct {
	Kind      string `json:"kind"`
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace,omitempty"`
}

// DeployPause mirrors internal/api's deployPause.
type DeployPause struct {
	Cause            string `json:"cause"`
	LastStartSeconds int    `json:"last_start_seconds,omitempty"`
	HoldSeconds      int    `json:"hold_seconds,omitempty"`
}

// ReplicaSpreadNote is why an app's replicas share one server, and the fix.
type ReplicaSpreadNote struct {
	Reason string `json:"reason"`
	Fix    string `json:"fix,omitempty"`
}

// AppPreviewOf names the app and pull request a preview app was deployed for.
type AppPreviewOf struct {
	App      string `json:"app"`
	PRNumber int    `json:"pr_number"`
}

// AppResource mirrors internal/api's appResource (apps.go). Field order
// and JSON tags match exactly, so a response decodes cleanly and a
// request encodes into exactly what the server expects.
type AppResource struct {
	// Helpers and HelpersNote are filled by GetApp only.
	Helpers     []AppHelper `json:"helpers,omitempty"`
	HelpersNote string      `json:"helpers_note,omitempty"`
	// ReleasedSavedChanges is filled by StartApp only: the start put saved changes live without approval.
	ReleasedSavedChanges bool `json:"released_saved_changes,omitempty"`
	// StartedOnRelease is filled by StartApp only: the app runs on its last released settings and SavedChangesWaiting
	// changes still wait for a deploy.
	StartedOnRelease    bool   `json:"started_on_release,omitempty"`
	SavedChangesWaiting int    `json:"saved_changes_waiting,omitempty"`
	Name                string `json:"name"`
	Image               string `json:"image"`
	// Target is set when the app runs on a connected Kubernetes cluster instead of a local container.
	Target *AppTarget `json:"target,omitempty"`
	// RegistryCredential names a stored registry credential, set on create, replaced or cleared on update.
	RegistryCredential string `json:"registry_credential,omitempty"`
	// RequireRefWarnings lists literal secrets held in an environment that requires references; names only.
	RequireRefWarnings []string `json:"require_ref_warnings,omitempty"`
	// TemplateID is the catalog template the app was deployed from, empty otherwise.
	TemplateID string `json:"template_id,omitempty"`
	// AppKind and KindSource come from the list and get payloads: card shape and how it was chosen.
	AppKind    string `json:"app_kind,omitempty"`
	KindSource string `json:"kind_source,omitempty"`
	// Preview is the list endpoint's thumbnail card with its render state (none, queued, rendering, ready, failed).
	Preview *AppPreviewCard `json:"preview,omitempty"`
	// PreviewOf is set by the list endpoint on pull request preview apps.
	PreviewOf *AppPreviewOf `json:"preview_of,omitempty"`
	// Summary is the list endpoint's compact card data; absent fields were not available.
	Summary *AppListSummary `json:"summary,omitempty"`
	// PendingImage is set while a rollout to a new image is in progress or
	// failed; Image is then the last image confirmed serving.
	PendingImage string `json:"pending_image,omitempty"`
	// ImageDigest is the content Image is pinned to, empty for a legacy tag.
	ImageDigest string `json:"image_digest,omitempty"`
	Port        int    `json:"port"`
	// Icon is the brand icon name shown in app lists. A pointer so an update can send "" to clear it and nil to keep it.
	Icon *string `json:"icon,omitempty"`
	// NextCache is the saved Next.js cache mode: none, redis, or empty when the spec decides.
	NextCache string `json:"next_cache,omitempty"`
	// NextImageCache is the saved Next.js image cache mode: persistent, none, or empty when the spec decides.
	NextImageCache string `json:"next_image_cache,omitempty"`
	// HostPort mirrors internal/api's appResource.HostPort: nil means
	// "let Docker assign one", a value pins the host-side port. Settable
	// on create and update, like Port.
	HostPort *int `json:"host_port,omitempty"`
	// BindAddress mirrors internal/api's appResource.BindAddress:
	// "private" (loopback only, the default), "public" (every
	// interface), or a literal IP. No omitempty: a response always
	// carries the resolved value.
	BindAddress string `json:"bind_address"`
	// Replicas and Strategy must round-trip: UpdateApp is a full replace, so
	// dropping them on a GET-then-PUT would reset a scaled app to defaults.
	Replicas int `json:"replicas,omitempty"`
	// ReplicaNodes is response-only: the node of each replica, "" being the control plane node.
	ReplicaNodes []string `json:"replica_nodes,omitempty"`
	// Workload, Suspended and ManagedByStack (GET only) are response-only: "per-node" for one
	// replica on every node, whether the app is stopped, and the stack that owns it.
	Workload       string   `json:"workload,omitempty"`
	Suspended      bool     `json:"suspended,omitempty"`
	ManagedByStack string   `json:"managed_by_stack,omitempty"`
	Strategy       string   `json:"strategy,omitempty"`
	Domains        []string `json:"domains,omitempty"`
	// Env holds MaskedEnvValue for sensitive keys; sending it back keeps the stored value.
	Env map[string]string `json:"env,omitempty"`
	// SecretEnv mirrors internal/api's appResource.SecretEnv: names of
	// env vars backed by encrypted secret storage, values held only in
	// Secrets below or set later via PUT .../secrets/{key}, never here.
	SecretEnv []string `json:"secret_env,omitempty"`
	// EnvVersion is read-only: send it back as expected_version when applying env changes.
	EnvVersion int `json:"env_version,omitempty"`
	// Secrets mirrors internal/api's appResource.Secrets: plaintext
	// values to encrypt and store for SecretEnv-named vars at create
	// time. Write-only, like SetSecretRequest's own Value: never
	// populated on a response.
	Secrets map[string]string `json:"secrets,omitempty"`
	// VaultEnv mirrors internal/api's appResource.VaultEnv: env vars
	// whose values resolve live from an external HashiCorp Vault
	// instance, never a value this platform stores. Settable at create
	// time, response-mirrors the store otherwise.
	VaultEnv map[string]AppVaultEnvRef `json:"vault_env,omitempty"`
	// DatabaseEnv is response-only: set it through the app's connections endpoints.
	DatabaseEnv map[string]AppDatabaseEnvRef `json:"database_env,omitempty"`
	Resources   *ServiceResources            `json:"resources,omitempty"`
	Health      *ServiceHealth               `json:"health,omitempty"`
	// Hooks mirrors internal/api's appResource.Hooks: settable on create
	// and update, like Resources/Health above.
	Hooks *ServiceHooks `json:"hooks,omitempty"`
	// PublishedPorts mirrors internal/api's appResource.PublishedPorts:
	// ports bound straight on the host (UDP), settable on create.
	PublishedPorts []PublishedPort `json:"published_ports,omitempty"`
	// NodeID mirrors internal/api's appResource.NodeID: response-only on
	// update, but settable at create time as an explicit placement
	// override (omitted entirely lets the server auto-place via simple
	// spread scheduling instead, see AutoPlaced below).
	NodeID string `json:"node_id,omitempty"`
	// AutoPlaced mirrors internal/api's appResource.AutoPlaced:
	// response-only, true when create left node_id unset and the server
	// picked a non-local node for it via simple spread scheduling.
	AutoPlaced bool `json:"auto_placed,omitempty"`
	// AutoDomain and DNS are set by CreateApp only: the address the apps base domain attached.
	AutoDomain string           `json:"auto_domain,omitempty"`
	DNS        *DomainDNSResult `json:"dns,omitempty"`
	// DeployAttemptID is set by CreateApp only: the recorded first deploy.
	DeployAttemptID string `json:"deploy_attempt_id,omitempty"`
	// ProjectID mirrors internal/api's appResource.ProjectID:
	// response-only, set via PUT /api/v1/apps/{name}/project.
	ProjectID string `json:"project_id,omitempty"`
	// EnvironmentID mirrors internal/api's appResource.EnvironmentID:
	// response-only, set via PUT /api/v1/apps/{name}/environment.
	EnvironmentID string `json:"environment_id,omitempty"`
	// StorageTargetID mirrors internal/api's appResource.StorageTargetID:
	// response-only, set via PUT/DELETE /api/v1/apps/{name}/storage
	// (SetAppStorage/ClearAppStorage).
	StorageTargetID string `json:"storage_target_id,omitempty"`
	// DatabaseAttachment is response-only: set it via PUT /api/v1/apps/{name}/database.
	DatabaseAttachment *AppDatabaseResource `json:"database_attachment,omitempty"`
	// EnvDirty mirrors internal/api's appResource.EnvDirty: true means
	// Env was saved since the running container was last recreated, so
	// the change is not live yet. Clears on restart or redeploy.
	EnvDirty bool `json:"env_dirty"`
	// Status is the rollup the list endpoint attaches; nil on every other endpoint.
	Status *AppStatusSummary `json:"status,omitempty"`
	// RebuildRequired and RebuildKeys are response-only on PUT: build-time
	// env keys (such as NEXT_PUBLIC_ or VITE_) changed, which need a rebuild to apply.
	RebuildRequired bool     `json:"rebuild_required,omitempty"`
	RebuildKeys     []string `json:"rebuild_keys,omitempty"`
	// PreviousReleaseHeldUntil mirrors internal/api's GET app payload: when
	// the kept previous release, an instant rollback target, is removed.
	PreviousReleaseHeldUntil string `json:"previous_release_held_until,omitempty"`
	// FallbackURL is the automatic sslip.io URL the app is routed under, also beside its own domains (GET only).
	FallbackURL string `json:"fallback_url,omitempty"`
	// StrategyReason and MemoryFromTemplate mirror the GET app payload: why a template pinned the strategy, and whether the memory limit is the template's recommendation.
	StrategyReason     string `json:"strategy_reason,omitempty"`
	MemoryFromTemplate bool   `json:"memory_from_template,omitempty"`
	// ReplicaSpread says why several replicas share one server (GET only).
	ReplicaSpread *ReplicaSpreadNote `json:"replica_spread,omitempty"`
	// DeployPause is set only when the next deploy will interrupt the app (GET only).
	DeployPause *DeployPause `json:"deploy_pause,omitempty"`
	// InstantUndo says whether a rollback only has to start the parked release (GET only).
	InstantUndo *InstantUndoStatus `json:"instant_undo,omitempty"`
	// Volumes mirrors internal/api's appResource.Volumes: this app's
	// declared named Docker volumes, response-only (declared through
	// app.yaml, not settable here).
	Volumes []AppVolumeResource `json:"volumes,omitempty"`
	// BindMounts mirrors internal/api's appResource.BindMounts: this
	// app's declared host-directory bind mounts, response-only
	// (declared through app.yaml or a compose import, not settable
	// here).
	BindMounts []AppBindMountResource `json:"bind_mounts,omitempty"`
	// Command mirrors internal/api's appResource.Command: overrides the
	// image's own default CMD, response-only (declared through app.yaml's
	// command: or a compose import, not settable here).
	Command []string `json:"command,omitempty"`
	// User and WorkingDir mirror internal/api's appResource; clear them with UpdateAppFields.
	User       string `json:"user,omitempty"`
	WorkingDir string `json:"working_dir,omitempty"`
	// PullPolicy mirrors internal/api's appResource.PullPolicy: "always"
	// forces a fresh image pull on every deploy, empty is the default
	// pull-if-absent behavior. Response-only (declared through a compose
	// import's pull_policy:, not settable here).
	PullPolicy string `json:"pull_policy,omitempty"`
	// PreviewEnvOverrides mirrors internal/api's
	// appResource.PreviewEnvOverrides: response-only, set via PUT/DELETE
	// /api/v1/apps/{name}/preview-env/{key} (SetAppPreviewEnvOverride/
	// ClearAppPreviewEnvOverride).
	PreviewEnvOverrides map[string]string `json:"preview_env_overrides,omitempty"`
	// Tags mirrors internal/api's appResource.Tags: names of every
	// store.Tag attached to this app, response-only, set via POST/DELETE
	// /api/v1/apps/{name}/tags (AttachAppTag/DetachAppTag).
	Tags []string `json:"tags,omitempty"`
}

// InstantUndoStatus mirrors application.InstantUndoStatus.
type InstantUndoStatus struct {
	Ready     bool   `json:"ready"`
	Code      string `json:"code,omitempty"`
	Reason    string `json:"reason,omitempty"`
	HeldUntil string `json:"held_until,omitempty"`
}

// TagResource mirrors internal/api's tagResource
// (internal/api/tags.go).
type TagResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at,omitempty"`
	// Counts come back from the list route only.
	AppCount      int `json:"app_count,omitempty"`
	ResourceCount int `json:"resource_count,omitempty"`
}

// RenameTagRequest is the body of PATCH /api/v1/tags/{id}.
type RenameTagRequest struct {
	Name string `json:"name"`
}

// CreateTagRequest mirrors internal/api's tagResource decode shape for
// POST /api/v1/tags: only Name is read on create.
type CreateTagRequest struct {
	Name string `json:"name"`
}

// AttachAppTagRequest mirrors internal/api's attachAppTagRequest: POST
// /api/v1/apps/{name}/tags' body, a tag name rather than an ID (see that
// type's own doc comment for why).
type AttachAppTagRequest struct {
	Name string `json:"name"`
}

// TagAppResource mirrors internal/api's tagAppResource: GET
// /api/v1/tags/{id}/apps' wire shape.
type TagAppResource struct {
	Name string `json:"name"`
}

// AppVaultEnvRef mirrors internal/api's appVaultEnvRef: one env var's
// { path, key } reference into an external Vault instance.
type AppVaultEnvRef struct {
	Path string `json:"path"`
	Key  string `json:"key"`
	// Conn and Version name a secret connection reference; empty Conn is the legacy Vault form.
	Conn    string `json:"conn,omitempty"`
	Version int    `json:"version,omitempty"`
}

// setAppPreviewEnvOverrideRequest mirrors internal/api's own
// setAppPreviewEnvOverrideRequest, the PUT .../preview-env/{key} request
// body.
type setAppPreviewEnvOverrideRequest struct {
	Value string `json:"value"`
}

// AppPreviewEnvOverride mirrors handleSetAppPreviewEnvOverride's own
// response shape: the env var key plus the preview-specific value just
// saved.
type AppPreviewEnvOverride struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	// Warnings are non-blocking problems with the saved value.
	Warnings []envrules.Issue `json:"warnings,omitempty"`
}

// setAppBranchEnvRequest mirrors internal/api's own
// setAppBranchEnvRequest, the POST .../branch-env request body.
type setAppBranchEnvRequest struct {
	BranchPattern string `json:"branch_pattern"`
	Key           string `json:"key"`
	Value         string `json:"value"`
	Secret        bool   `json:"secret"`
}

// AppBranchEnvOverride mirrors internal/api's branchEnvOverrideResource:
// one branch-scoped env var override. Value is always "" for a
// secret-marked entry, never echoed back once saved.
type AppBranchEnvOverride struct {
	ID            string `json:"id"`
	BranchPattern string `json:"branch_pattern"`
	Key           string `json:"key"`
	Value         string `json:"value"`
	Secret        bool   `json:"secret"`
	UpdatedAt     string `json:"updated_at"`
	// Warnings is only set on a write response.
	Warnings []envrules.Issue `json:"warnings,omitempty"`
}

// setPRPreviewEnvRequest mirrors internal/api's setPRPreviewEnvRequest.
type setPRPreviewEnvRequest struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Secret bool   `json:"secret"`
}

// PRPreviewEnvOverride mirrors internal/api's prPreviewEnvResource: one env
// override for a single pull request's preview. Value is "" for a secret.
type PRPreviewEnvOverride struct {
	ID        string `json:"id"`
	Key       string `json:"key"`
	Value     string `json:"value"`
	Secret    bool   `json:"secret"`
	UpdatedAt string `json:"updated_at"`
}

// AppVolumeResource mirrors internal/api's appVolumeResource
// (app_volumes.go): one of an app's named Docker volumes, identified by
// its logical name (what an operator wrote in app.yaml), not the
// resolved, platform-prefixed Docker volume name.
type AppVolumeResource struct {
	Name          string `json:"name"`
	ContainerPath string `json:"container_path"`
}

// SetAppVolumesRequest mirrors internal/api's setAppVolumesRequest
// (apps_volumes_attach.go): the service's whole desired volume list,
// full-replace like SetAppEgressPolicyRequest.
type SetAppVolumesRequest struct {
	Volumes []AppVolumeResource `json:"volumes"`
}

// SetAppVolumesResponse mirrors internal/api's setAppVolumesResponse.
type SetAppVolumesResponse struct {
	Name    string              `json:"name"`
	Volumes []AppVolumeResource `json:"volumes,omitempty"`
}

// AppBindMountResource mirrors internal/api's appBindMountResource
// (app_volumes.go): one of an app's bind-mounted host directories.
type AppBindMountResource struct {
	HostPath      string `json:"host_path"`
	ContainerPath string `json:"container_path"`
	ReadOnly      bool   `json:"read_only,omitempty"`
}

// LogDrainResource mirrors internal/api's logDrainResource
// (apps_log_drain.go): GET/PUT /api/v1/apps/{name}/log-drain's wire
// shape. Type is "http", "syslog", "splunk" or "elasticsearch", validated server-side.
type LogDrainResource struct {
	AppName string `json:"app_name"`
	Type    string `json:"type"`
	Target  string `json:"target"`
	Enabled bool   `json:"enabled"`
	// HeaderName is returned; HeaderSet says a value is stored, the value is never returned.
	HeaderName string `json:"header_name,omitempty"`
	HeaderSet  bool   `json:"header_set,omitempty"`
	// Index and TokenSet belong to a splunk drain; the token is never returned.
	Index    string `json:"index,omitempty"`
	TokenSet bool   `json:"token_set,omitempty"`
	// Username is the basic auth user of an elasticsearch drain.
	Username string `json:"username,omitempty"`
	// Delivery is nil for a disabled drain or an older server.
	Delivery *LogDrainDelivery `json:"delivery,omitempty"`
}

// LogDrainDelivery mirrors internal/api's logDrainDelivery. State is "no_data", "ok" or "failing".
type LogDrainDelivery struct {
	State         string     `json:"state"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastErrorAt   *time.Time `json:"last_error_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	Failures      int        `json:"failures,omitempty"`
	DroppedLines  int64      `json:"dropped_lines,omitempty"`
	Fix           string     `json:"fix,omitempty"`
}

// SetLogDrainRequest mirrors internal/api's setLogDrainRequest.
type SetLogDrainRequest struct {
	Type    string `json:"type"`
	Target  string `json:"target"`
	Enabled bool   `json:"enabled"`
	// HeaderValue is write only; empty keeps the stored value, empty HeaderName clears the header.
	HeaderName  string `json:"header_name,omitempty"`
	HeaderValue string `json:"header_value,omitempty"`
	// Token is the write only Splunk HEC token; empty keeps the stored one.
	Token    string `json:"token,omitempty"`
	Index    string `json:"index,omitempty"`
	Username string `json:"username,omitempty"`
	// ExpectedType and ExpectedTarget refuse the write when the stored drain differs.
	ExpectedType   string `json:"expected_type,omitempty"`
	ExpectedTarget string `json:"expected_target,omitempty"`
}

// BuildTriggerRequest mirrors internal/api's triggerBuildRequest
// (internal/api/builds.go). Ref is required server-side (handleTriggerBuild
// rejects an empty one with 400), so every caller of TriggerBuild must
// resolve a real ref before sending this, never leave it blank.
type BuildTriggerRequest struct {
	// Message says why, kept as the deploy's note.
	Message   string                   `json:"message,omitempty"`
	RepoURL   string                   `json:"repo_url"`
	Ref       string                   `json:"ref"`
	ImageRepo string                   `json:"image_repo,omitempty"`
	Build     BuildTriggerRequestBuild `json:"build,omitempty"`
	// DetectedFramework mirrors triggerBuildRequest.DetectedFramework: the
	// human-readable framework name a prior DetectFramework call reported
	// for this exact repo/ref, stored on the resulting deploy_attempts row.
	DetectedFramework string `json:"detected_framework,omitempty"`
	// NoCache rebuilds every layer once; only Dockerfile builds accept it.
	NoCache bool `json:"no_cache,omitempty"`
	// UploadHash builds a directory sent with UploadSource instead of a git checkout; RepoURL and Ref stay empty.
	UploadHash string `json:"upload_hash,omitempty"`
	// InlineSource builds pasted Dockerfile text plus optional files; RepoURL and Ref stay empty.
	InlineSource *InlineSource `json:"inline_source,omitempty"`
}

// InlineSource is a Dockerfile and extra build context files sent as text, no git repository needed.
type InlineSource struct {
	Dockerfile string       `json:"dockerfile"`
	Files      []InlineFile `json:"files,omitempty"`
}

// InlineFile is one extra build context file of an InlineSource, at a clean relative path.
type InlineFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// BuildTriggerRequestBuild is BuildTriggerRequest's nested build.* input
// (internal/api/builds.go's triggerBuildBuildInput), matching the same
// fields app.yaml's own build: block has. Type left empty defaults
// server-side to a Dockerfile build. Image is only meaningful for
// Type == "image": a prebuilt registry reference deployed as-is, no
// repo/ref/build needed.
type BuildTriggerRequestBuild struct {
	Type string `json:"type,omitempty"`
	Path string `json:"path,omitempty"`
	// BaseDirectory scopes the build context to a subdirectory of the
	// repo, for a monorepo. Not meaningful for Type == "image".
	BaseDirectory string `json:"base_directory,omitempty"`
	Image         string `json:"image,omitempty"`
	// Args are Dockerfile build-time ARG values. Only meaningful for
	// Type == "dockerfile".
	Args map[string]string `json:"args,omitempty"`
}

// BuildTriggerResponse mirrors internal/api's triggerBuildResponse:
// handleTriggerBuild is asynchronous (202 Accepted, the fetch and build
// run in a background goroutine), so this carries only the new deploy
// attempt's id, not a finished image tag. Poll its outcome via
// "apps deploys list"/"apps deploys logs", the same deploy_attempts row
// a git-push-triggered deploy produces.
type BuildTriggerResponse struct {
	ID string `json:"id,omitempty"`
	// Warning says the deploy message was not kept.
	Warning string `json:"warning,omitempty"`
	// Status is "queued" when the build waits behind another deploy.
	Status        string `json:"status,omitempty"`
	QueuePosition int    `json:"queue_position,omitempty"`
	WaitReason    string `json:"wait_reason,omitempty"`
	// WaitingForNode is set, with status "held", when the build waits for the app's offline server.
	WaitingForNode *NodeWait `json:"waiting_for_node,omitempty"`
	// GitSourceNote says what the build did to the app's git source.
	GitSourceNote string `json:"git_source_note,omitempty"`
	// Webhook says whether push-to-deploy was set up when the build connected a git source.
	Webhook *BuildWebhookOutcome `json:"webhook,omitempty"`
}

// NodeWait mirrors internal/api nodeWaitResource: the offline server a deploy waits for and until when.
type NodeWait struct {
	Node      string    `json:"node"`
	ExpiresAt time.Time `json:"expires_at"`
}

// BuildWebhookOutcome mirrors internal/api pushWebhookStatus.
type BuildWebhookOutcome struct {
	Registered bool   `json:"registered"`
	Reason     string `json:"reason,omitempty"`
	NextStep   string `json:"next_step,omitempty"`
}

// DeployTriggerRequest mirrors internal/api's deployTriggerRequest
// (internal/api/deploys.go).
type DeployTriggerRequest struct {
	// Message says why, kept as the deploy's note.
	Message string `json:"message,omitempty"`
	Image   string `json:"image"`
	Confirm bool   `json:"confirm,omitempty"`
	// Pull re-resolves the tag and fails if the registry is unreachable.
	Pull           bool   `json:"pull,omitempty"`
	Rollback       bool   `json:"rollback,omitempty"`
	OverrideFreeze bool   `json:"override_freeze,omitempty"`
	OverrideReason string `json:"override_reason,omitempty"`
	// OverridePolicy deploys past a blocking deploy policy; the server requires root and a reason.
	OverridePolicy       bool   `json:"override_policy,omitempty"`
	OverridePolicyReason string `json:"override_policy_reason,omitempty"`
	// OverridePolicyCodes are the violation codes accepted; the server refuses when another one blocks.
	OverridePolicyCodes []string `json:"override_policy_codes,omitempty"`
	// QueueWhileOffline records the change as pending when the app's node is offline.
	QueueWhileOffline bool `json:"queue_while_offline,omitempty"`
	// ReleaseID deploys that release of the app (see "releases list").
	ReleaseID string `json:"release_id,omitempty"`
	// RerunOf names the failed attempt being retried.
	RerunOf string `json:"rerun_of,omitempty"`
}

// DeployTriggerResult mirrors internal/api's deployTriggerResult
// (deploys.go): the common case is a flat AppResource on the wire
// (*AppResource is embedded so those fields promote to the top level,
// unchanged from before this type existed), PendingApproval is only
// ever set instead, when the target environment is protected and the
// deploy/promote was accepted as a pending approval rather than applied.
type DeployTriggerResult struct {
	*AppResource
	PendingApproval *DeployApprovalResource `json:"pending_approval,omitempty"`
	// Scheduled is set instead of an app when a promotion was accepted for later.
	Scheduled *ScheduledDeploy `json:"scheduled,omitempty"`
	// WaitingForNode is set when nothing changed yet because the app's server is offline.
	WaitingForNode *NodeWait `json:"waiting_for_node,omitempty"`
	// DeployID is the attempt this trigger created; empty from older servers.
	DeployID string `json:"deploy_id,omitempty"`
	// Warning is the server's note on an accepted deploy, such as a message it could not keep.
	Warning string `json:"warning,omitempty"`
	// Serving is "live" or "pending" for a Pages rollback; empty for other deploys.
	Serving string `json:"serving,omitempty"`
}

// DeployApprovalResource mirrors internal/api's deployApprovalResource
// (deploy_approvals.go): a pending or decided two-person approval gate
// on a deploy/promote into a protected environment.
type DeployApprovalResource struct {
	ID                string `json:"id"`
	ServiceName       string `json:"service_name"`
	SourceServiceName string `json:"source_service_name,omitempty"`
	EnvironmentID     string `json:"environment_id"`
	Action            string `json:"action"`
	Image             string `json:"image"`
	Status            string `json:"status"`
	RequestedByType   string `json:"requested_by_type"`
	RequestedBy       string `json:"requested_by"`
	RequestedByName   string `json:"requested_by_name"`
	ApprovedByType    string `json:"approved_by_type,omitempty"`
	ApprovedBy        string `json:"approved_by,omitempty"`
	ApprovedByName    string `json:"approved_by_name,omitempty"`
	Reason            string `json:"reason,omitempty"`
	CreatedAt         string `json:"created_at"`
	ExpiresAt         string `json:"expires_at"`
	DecidedAt         string `json:"decided_at,omitempty"`
	ApprovalsRequired int    `json:"approvals_required,omitempty"`
	ApprovalsReceived int    `json:"approvals_received,omitempty"`
	// Vulnerabilities is why the vulnerability gate held a promote for review.
	Vulnerabilities *PromoteVuln `json:"vulnerabilities,omitempty"`
	// HeldPath is the request a release replays, set for a held agent action or a delete with options.
	HeldPath string `json:"held_path,omitempty"`
	// StateDigest identifies the app state a held agent action was approved against.
	StateDigest string `json:"state_digest,omitempty"`
	// CurrentStateDigest is that state now, on pending holds; approving sends it back.
	CurrentStateDigest string `json:"current_state_digest,omitempty"`
	// AlsoRemoves lists what approving a parked app delete removes besides the app.
	AlsoRemoves []string `json:"also_removes,omitempty"`
	// ComposePath and Profiles are what a held compose deploy releases; Profiles is nil for any other approval.
	// DeployedProfiles is what the last deploy enabled, nil when unknown or already decided.
	ComposePath      string   `json:"compose_path,omitempty"`
	Profiles         []string `json:"profiles,omitzero"`
	DeployedProfiles []string `json:"deployed_profiles,omitzero"`
	// PortChoices is the port answers a held compose deploy would apply, one line each.
	PortChoices []string `json:"port_choices,omitempty"`
}

// DeployApprovalListResult mirrors internal/api's
// deployApprovalListResponse (GET /api/v1/deploy-approvals).
type DeployApprovalListResult struct {
	Approvals []DeployApprovalResource `json:"approvals"`
}

// RejectDeployApprovalRequest mirrors internal/api's
// rejectDeployApprovalRequest (POST .../deploy-approvals/{id}/reject).
type RejectDeployApprovalRequest struct {
	Reason string       `json:"reason,omitempty"`
	StepUp *StepUpProof `json:"step_up,omitempty"`
}

// ApproveDeployApprovalRequest is the optional body of POST .../approve.
type ApproveDeployApprovalRequest struct {
	StepUp *StepUpProof `json:"step_up,omitempty"`
	// StateDigest is the current_state_digest the approver read; a held agent action needs it.
	StateDigest string `json:"state_digest,omitempty"`
}

// DeployApprovalDecisionResult mirrors internal/api's
// deployApprovalDecisionResponse (POST .../deploy-approvals/{id}/approve).
type DeployApprovalDecisionResult struct {
	Approval DeployApprovalResource `json:"approval"`
	App      AppResource            `json:"app"`
	// Cleanup reports what an approved delete removed or kept outside the app.
	Cleanup []RemovalResult `json:"cleanup,omitempty"`
	// VolumesKept lists data an approved delete was asked to destroy but could not.
	VolumesKept []KeptVolume `json:"volumes_kept,omitempty"`
	// TeardownPending means the app is gone but its containers are still being removed.
	TeardownPending bool `json:"teardown_pending,omitempty"`
}

// PublishedPort is one host-published port, protocol tcp or udp.
type PublishedPort struct {
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol,omitempty"`
	// Bind is this port's own bind (private or public); empty follows the app's bind.
	Bind string `json:"bind,omitempty"`
}

// ComposeDeployResult mirrors internal/api's composeDeployResponse
// (internal/api/apps_compose.go).
type ComposeDeployResult struct {
	AppID    string          `json:"app_id"`
	Services []AppResource   `json:"services"`
	Notices  []ComposeNotice `json:"notices,omitempty"`
	// Setup says how a template deploy handled the first login and mail.
	Setup *TemplateSetupResult `json:"setup,omitempty"`
}

// ComposeNotice mirrors internal/api's composeNoticeResult: a compose key
// that parsed but is not applied as Docker Compose would.
type ComposeNotice struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

// ConditionResource mirrors internal/reconcile.Condition, the wire shape
// both GET /api/v1/apps/{name}/deploys (internal/api/deploys.go's
// handleDeployHistory) and GET /api/v1/databases/{name}/status
// (internal/api/databases.go's handleDatabaseStatus) return. The source
// type carries no json struct tags, so its field names are the wire
// field names verbatim; the tags here just make that explicit rather
// than relying on encoding/json's case-insensitive match.
type ConditionResource struct {
	Type               string    `json:"Type"`
	Status             string    `json:"Status"`
	Reason             string    `json:"Reason"`
	Message            string    `json:"Message"`
	LastTransitionTime time.Time `json:"LastTransitionTime"`
}

// AppStatus mirrors internal/api's appStatusResource. The outcome fields
// are empty for an app with no deploys or an older server.
type AppStatus struct {
	Conditions               []ConditionResource `json:"conditions"`
	DeployID                 string              `json:"deploy_id,omitempty"`
	Outcome                  string              `json:"outcome,omitempty"`
	OutcomeReason            string              `json:"outcome_reason,omitempty"`
	RolloutCrashLoopRestarts int                 `json:"rollout_crash_loop_restarts,omitempty"`
}

// NetworkResource mirrors internal/api's networkResource
// (internal/api/network.go): the live traffic path, container's declared
// port plus whatever host port Docker currently has bound.
type NetworkResource struct {
	ContainerPort int  `json:"container_port"`
	HostPort      int  `json:"host_port,omitempty"`
	Running       bool `json:"running"`
	// FallbackURL is the zero-config sslip.io URL this app is reachable
	// at, alone or beside its own domains; empty when none is routed. See
	// internal/api's own networkResource.FallbackURL doc comment.
	FallbackURL string `json:"fallback_url,omitempty"`
	// FallbackEnabled is the platform-wide automatic hostname toggle.
	FallbackEnabled bool `json:"fallback_enabled"`
	// PublicHost is the server address the fallback hostname is built from.
	PublicHost string `json:"public_host,omitempty"`
}

// LogEntryResource mirrors internal/api's logEntryResource
// (internal/api/logs.go).
type LogEntryResource struct {
	Timestamp  time.Time       `json:"timestamp"`
	Stream     string          `json:"stream"`
	Message    string          `json:"message"`
	Structured bool            `json:"structured"`
	FieldsJSON json.RawMessage `json:"fields,omitempty"`
	// Level is the server-detected level, empty when the line has none.
	Level string `json:"level,omitempty"`
	// Container and Process say what wrote the line; Process is empty when unknown.
	Container string `json:"container,omitempty"`
	Process   string `json:"process,omitempty"`
	// Count, First and Last describe a collapsed run of identical lines.
	Count int       `json:"count,omitempty"`
	First time.Time `json:"first,omitzero"`
	Last  time.Time `json:"last,omitzero"`
}

// LogStreamEntry mirrors internal/api's sseLogEvent
// (internal/api/deploy_attempts.go), the exact JSON payload
// GET /api/v1/apps/{name}/logs/stream sends on each SSE "data:" line. At is
// RFC3339Nano, empty for synthesized lines and older servers.
type LogStreamEntry struct {
	Line   string `json:"line"`
	Stream string `json:"stream"`
	At     string `json:"at,omitempty"`
}

// logsResponse mirrors internal/api's logsResponse (internal/api/logs.go).
type logsResponse struct {
	Entries []LogEntryResource `json:"entries"`
	// Total is how many entries matched before limit trimmed the list.
	Total int `json:"total"`
}

// SlowQueryEntryResource mirrors internal/api's slowQueryEntryResource
// (internal/api/database_slow_queries.go).
type SlowQueryEntryResource struct {
	Timestamp    time.Time `json:"timestamp"`
	DurationMs   float64   `json:"duration_ms"`
	Query        string    `json:"query"`
	RowsExamined int64     `json:"rows_examined,omitempty"`
}

// slowQueriesResponse mirrors internal/api's slowQueriesResponse
// (internal/api/database_slow_queries.go).
type slowQueriesResponse struct {
	Entries []SlowQueryEntryResource `json:"entries"`
	Total   int                      `json:"total"`
}

// SlowQueryGroup is one statement shape, literals removed, with its totals.
type SlowQueryGroup struct {
	Query   string  `json:"query"`
	Count   int     `json:"count"`
	TotalMs float64 `json:"total_ms"`
	MaxMs   float64 `json:"max_ms"`
}

type slowQueryGroupsResponse struct {
	Groups []SlowQueryGroup `json:"groups"`
	Total  int              `json:"total"`
}

// ExecRequest mirrors internal/api's execRequest (internal/api/exec.go).
// Command is required server-side and is never shell-interpreted: a
// caller who wants shell features (pipes, redirection, env expansion)
// passes Command: "sh", Args: []string{"-c", "..."} explicitly, the same
// contract the server documents.
type ExecRequest struct {
	Command        string   `json:"command"`
	Args           []string `json:"args,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
}

// ExecResponse mirrors internal/api's execResponse. ExitCode is always
// the remote command's real exit code, never a client-level sentinel.
type ExecResponse struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr,omitempty"`
	ExitCode  int    `json:"exit_code"`
	Truncated bool   `json:"truncated,omitempty"`
}

// DomainResource mirrors internal/api's domainResource
// (internal/api/ingress_settings.go).
type DomainResource struct {
	Domain      string `json:"domain"`
	ServiceName string `json:"service_name"`
	// Automatic marks a generated sslip.io hostname rather than a configured domain.
	Automatic bool `json:"automatic,omitempty"`
	// Preview marks a pull request preview's hostname.
	Preview bool `json:"preview,omitempty"`
	// TLSOwner is who terminates TLS: acme, internal, proxy or custom.
	TLSOwner string `json:"tls_owner,omitempty"`
	// ReachableURL is the link to open; ReachableReason says why it is empty.
	ReachableURL    string `json:"reachable_url,omitempty"`
	ReachableReason string `json:"reachable_reason,omitempty"`
	// Kind is app or standalone; Target is where a standalone domain proxies.
	Kind   string `json:"kind,omitempty"`
	Target string `json:"target,omitempty"`
	// MaintenanceEnabled and HasBasicAuth say what visitors currently meet on this domain.
	MaintenanceEnabled bool `json:"maintenance_enabled,omitempty"`
	HasBasicAuth       bool `json:"has_basic_auth,omitempty"`
	// Issues are problems the last ingress pass found for this domain.
	Issues []DomainIssue `json:"issues,omitempty"`
	// Fallback is true when the stored certificate is the untrusted local-issuer fallback.
	Fallback bool `json:"fallback,omitempty"`
	// ACMEFailure is set when the CA last refused this hostname; TLSDaysLeft is set once a certificate covers it.
	ACMEFailure *DomainACMEFailure `json:"acme_failure,omitempty"`
	TLSDaysLeft *int               `json:"tls_days_left,omitempty"`
}

// DomainACMEFailure is the CA error shown on a domain that has no certificate.
type DomainACMEFailure struct {
	Error string `json:"error"`
}

// DomainIssue is one dropped or downgraded-domain finding from the ingress pass.
type DomainIssue struct {
	Domain   string `json:"domain"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// CloudflareDNSResource mirrors internal/api's cloudflareDNSResource
// (internal/api/cloudflare_dns.go): GET/PUT/DELETE
// /api/v1/settings/cloudflare-dns's wire shape. The token itself never
// appears here in either direction.
type CloudflareDNSResource struct {
	Enabled  bool `json:"enabled"`
	HasToken bool `json:"has_token"`
}

// UpdateCloudflareDNSRequest mirrors internal/api's
// updateCloudflareDNSRequest. Token empty on an update means "leave the
// currently stored token unchanged".
type UpdateCloudflareDNSRequest struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token,omitempty"`
}

// Route53DNSResource mirrors internal/api's route53DNSResource
// (internal/api/route53_dns.go): GET/PUT/DELETE
// /api/v1/settings/route53-dns's wire shape. Neither credential half
// ever appears here in either direction. A second, independent ACME
// DNS-01 provider from CloudflareDNSResource, not a replacement.
type Route53DNSResource struct {
	Enabled            bool   `json:"enabled"`
	Region             string `json:"region,omitempty"`
	HostedZoneID       string `json:"hosted_zone_id,omitempty"`
	HasAccessKeyID     bool   `json:"has_access_key_id"`
	HasSecretAccessKey bool   `json:"has_secret_access_key"`
}

// UpdateRoute53DNSRequest mirrors internal/api's
// updateRoute53DNSRequest. AccessKeyID/SecretAccessKey empty on an
// update means "leave the currently stored credential unchanged"; the
// two are set together or not at all.
type UpdateRoute53DNSRequest struct {
	Enabled         bool   `json:"enabled"`
	Region          string `json:"region,omitempty"`
	HostedZoneID    string `json:"hosted_zone_id,omitempty"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
}

// CloudflareTunnelResource mirrors internal/api's cloudflareTunnelResource
// (internal/api/cloudflare_tunnel.go): GET/PUT/DELETE
// /api/v1/settings/cloudflare-tunnel's wire shape. The token itself
// never appears here in either direction. A distinct credential and
// endpoint from CloudflareDNSResource: this one runs the cloudflared
// container, that one configures ACME's DNS-01 challenge.
type CloudflareTunnelResource struct {
	Enabled  bool   `json:"enabled"`
	HasToken bool   `json:"has_token"`
	Status   string `json:"status"`
	Message  string `json:"message,omitempty"`
	Network  string `json:"network,omitempty"`
	// Subnet and Commands are set only while status is "degraded".
	Subnet   string   `json:"subnet,omitempty"`
	Commands []string `json:"commands,omitempty"`
	// Services are the URLs to use for public hostnames on this install.
	Services CloudflareTunnelServices `json:"services"`
	// Problem is "firewall" or "origin" while degraded.
	Problem string `json:"problem,omitempty"`
	// DSM means firewall rules are set in the Synology control panel.
	DSM bool `json:"dsm,omitempty"`
}

// CloudflareTunnelServices are the service URLs built from the real listeners.
type CloudflareTunnelServices struct {
	Dashboard string `json:"dashboard,omitempty"`
	Apps      string `json:"apps"`
}

// CloudflareTunnelCheck is the answer of POST /api/v1/settings/cloudflare-tunnel/check.
type CloudflareTunnelCheck struct {
	Hostname   string `json:"hostname"`
	Result     string `json:"result"`
	StatusCode int    `json:"status_code,omitempty"`
	Message    string `json:"message"`
	// Service is the value to paste into the public hostname.
	Service string `json:"service,omitempty"`
	// ThisServer is true only when the request arrived at this instance over https.
	ThisServer bool `json:"this_server"`
}

// CloudflareTunnelLoggedRoute is one route read from the connector log.
type CloudflareTunnelLoggedRoute struct {
	Hostname  string   `json:"hostname"`
	Service   string   `json:"service"`
	Path      string   `json:"path,omitempty"`
	Error     string   `json:"error,omitempty"`
	Suggested string   `json:"suggested,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
}

// PublishAppRequest is the body of POST /api/v1/domains/publish.
type PublishAppRequest struct {
	AppID            string `json:"app_id"`
	Hostname         string `json:"hostname"`
	TunnelID         string `json:"tunnel_id,omitempty"`
	DryRun           bool   `json:"dry_run"`
	Overwrite        bool   `json:"overwrite"`
	ReplaceConnector bool   `json:"replace_connector"`
	PlanHash         string `json:"plan_hash,omitempty"`
}

// PublishAdvice is the suggested way to make an app public.
type PublishAdvice struct {
	Recommended string `json:"recommended"`
	Reason      string `json:"reason"`
}

// PublishedHost is one hostname publishing set up for an app.
type PublishedHost struct {
	Hostname string `json:"hostname"`
	AppID    string `json:"app_id"`
	TunnelID string `json:"tunnel_id"`
	Service  string `json:"service"`
}

// PublishApp is the answer of the publish and unpublish routes.
type PublishApp struct {
	Hostname     string                  `json:"hostname,omitempty"`
	AppID        string                  `json:"app_id"`
	Advice       PublishAdvice           `json:"advice"`
	Manual       bool                    `json:"manual,omitempty"`
	Service      string                  `json:"service"`
	Target       string                  `json:"target,omitempty"`
	TunnelName   string                  `json:"tunnel_name,omitempty"`
	DryRun       bool                    `json:"dry_run"`
	Changes      []DashboardTunnelChange `json:"changes"`
	NeedsConfirm []string                `json:"needs_confirm,omitempty"`
	PlanHash     string                  `json:"plan_hash,omitempty"`
	CheckResult  string                  `json:"check_result,omitempty"`
}

// DashboardTunnelRequest is the body of POST /api/v1/settings/dashboard-tunnel.
type DashboardTunnelRequest struct {
	Hostname           string `json:"hostname"`
	TunnelID           string `json:"tunnel_id,omitempty"`
	DryRun             bool   `json:"dry_run"`
	Overwrite          bool   `json:"overwrite"`
	ReplaceConnector   bool   `json:"replace_connector"`
	AcceptPasskeyReset bool   `json:"accept_passkey_reset,omitempty"`
}

// DashboardTunnelChange is one planned or applied change.
type DashboardTunnelChange struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

// DashboardTunnel is the answer of POST /api/v1/settings/dashboard-tunnel.
type DashboardTunnel struct {
	Hostname       string                  `json:"hostname"`
	Service        string                  `json:"service"`
	TunnelID       string                  `json:"tunnel_id,omitempty"`
	TunnelName     string                  `json:"tunnel_name"`
	DryRun         bool                    `json:"dry_run"`
	Changes        []DashboardTunnelChange `json:"changes"`
	NeedsConfirm   []string                `json:"needs_confirm,omitempty"`
	URLSet         bool                    `json:"url_set,omitempty"`
	CheckResult    string                  `json:"check_result,omitempty"`
	PasskeyWarning string                  `json:"passkey_warning,omitempty"`
}

// CloudflareTunnelLogsResource is GET /api/v1/settings/cloudflare-tunnel/logs.
type CloudflareTunnelLogsResource struct {
	Available bool   `json:"available"`
	Logs      string `json:"logs"`
}

// UpdateCloudflareTunnelRequest mirrors internal/api's
// updateCloudflareTunnelRequest. Token empty on an update means "leave
// the currently stored token unchanged".
type UpdateCloudflareTunnelRequest struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token,omitempty"`
}

// VaultSettingsResource mirrors internal/api's vaultSettingsResource
// (internal/api/vault_settings.go): GET/PUT/DELETE
// /api/v1/settings/vault's wire shape. The credential (a Vault token or
// AppRole secret ID, depending on AuthMethod) never appears here in
// either direction.
type VaultSettingsResource struct {
	Enabled       bool   `json:"enabled"`
	Address       string `json:"address"`
	AuthMethod    string `json:"auth_method"`
	Namespace     string `json:"namespace,omitempty"`
	RoleID        string `json:"role_id,omitempty"`
	MountPath     string `json:"mount_path"`
	HasCredential bool   `json:"has_credential"`

	CredentialRotatedAt string `json:"credential_rotated_at,omitempty"`
	PreviousExpiresAt   string `json:"previous_expires_at,omitempty"`

	Warnings []string `json:"warnings,omitempty"`
}

// UpdateVaultSettingsRequest mirrors internal/api's
// updateVaultSettingsRequest. Credential empty on an update means "leave
// the currently stored credential unchanged".
type UpdateVaultSettingsRequest struct {
	Enabled    bool   `json:"enabled"`
	Address    string `json:"address"`
	AuthMethod string `json:"auth_method"`
	Namespace  string `json:"namespace,omitempty"`
	RoleID     string `json:"role_id,omitempty"`
	MountPath  string `json:"mount_path,omitempty"`
	Credential string `json:"credential,omitempty"`
}

// RegistrySettingsResource mirrors internal/api's registrySettingsResource
// (internal/api/registry_settings.go): GET/PUT/DELETE
// /api/v1/settings/registry's wire shape. Password is write-once: it is
// only ever populated in the response to a PUT call that generates a
// fresh credential (the registry's first enable), empty every other
// time.
type RegistrySettingsResource struct {
	Enabled        bool   `json:"enabled"`
	Host           string `json:"host,omitempty"`
	Username       string `json:"username,omitempty"`
	HasCredentials bool   `json:"has_credentials"`
	Status         string `json:"status"`
	Message        string `json:"message,omitempty"`
	Password       string `json:"password,omitempty"`
}

// UpdateRegistrySettingsRequest mirrors internal/api's
// updateRegistrySettingsRequest.
type UpdateRegistrySettingsRequest struct {
	Enabled bool   `json:"enabled"`
	Host    string `json:"host,omitempty"`
}

// RegistryRepositoriesResource mirrors internal/api's
// registryRepositoriesResponse (internal/api/registry_catalog.go): GET
// /api/v1/registry/repositories's wire shape.
type RegistryRepositoriesResource struct {
	Repositories []string `json:"repositories"`
}

// RegistryTagsResource mirrors internal/api's registryTagsResponse: GET
// /api/v1/registry/tags's wire shape.
type RegistryTagsResource struct {
	Repository string   `json:"repository"`
	Tags       []string `json:"tags"`
}

// OAuth provider names accepted by GET/PUT /api/v1/settings/oauth[/{provider}],
// redeclared from internal/store.OAuthProvider* rather than imported, the
// same reasoning as ServiceResources above.
const (
	OAuthProviderGoogle      = "google"
	OAuthProviderGitHub      = "github"
	OAuthProviderOIDC        = "oidc"
	OAuthProviderMicrosoft   = "microsoft"
	OAuthProviderGitLab      = "gitlab"
	OAuthProviderBitbucket   = "bitbucket"
	OAuthProviderDiscord     = "discord"
	OAuthProviderSlack       = "slack"
	OAuthProviderLinkedIn    = "linkedin"
	OAuthProviderTwitch      = "twitch"
	OAuthProviderFacebook    = "facebook"
	OAuthProviderLinear      = "linear"
	OAuthProviderVercel      = "vercel"
	OAuthProviderHuggingFace = "huggingface"
	OAuthProviderFigma       = "figma"
	OAuthProviderSalesforce  = "salesforce"
	OAuthProviderCodeberg    = "codeberg"
	OAuthProviderCognito     = "cognito"
	OAuthProviderDropbox     = "dropbox"
	OAuthProviderKakao       = "kakao"
	OAuthProviderPatreon     = "patreon"
)

// Email backends accepted by EmailSettingsResource.Backend.
const (
	EmailBackendSMTP = "smtp"
	EmailBackendSES  = "ses"
)

// DomainBasicAuthResource mirrors internal/api's domainBasicAuthResource
// (internal/api/domain_basic_auth.go): GET/PUT/DELETE
// /api/v1/apps/{name}/domains/{domain}/auth's wire shape. The password
// itself never appears here in either direction.
type DomainBasicAuthResource struct {
	Domain      string `json:"domain"`
	Enabled     bool   `json:"enabled"`
	Username    string `json:"username,omitempty"`
	HasPassword bool   `json:"has_password"`
}

// SetDomainBasicAuthRequest mirrors internal/api's
// setDomainBasicAuthRequest. Password empty on an update means "leave
// the currently stored password unchanged".
type SetDomainBasicAuthRequest struct {
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
}

// DomainMaintenanceResource mirrors internal/api's
// domainMaintenanceResource: GET/PUT/DELETE
// /api/v1/apps/{name}/domains/{domain}/maintenance's wire shape.
type DomainMaintenanceResource struct {
	Domain            string   `json:"domain"`
	Enabled           bool     `json:"enabled"`
	Title             string   `json:"title,omitempty"`
	Message           string   `json:"message,omitempty"`
	RetryAfterSeconds int      `json:"retry_after_seconds,omitempty"`
	Until             string   `json:"until,omitempty"`
	WindowID          string   `json:"window_id,omitempty"`
	Bypass            []string `json:"bypass,omitempty"`
	BypassHealthCheck bool     `json:"bypass_health_check"`
	StartedAt         string   `json:"started_at,omitempty"`
	AutoOffAt         string   `json:"auto_off_at,omitempty"`
	// Ongoing is true when the status page shows this as ongoing maintenance.
	Ongoing bool `json:"ongoing,omitempty"`
	// AlertsSilenced is true while a maintenance silence mutes the app's probe alerts.
	AlertsSilenced bool   `json:"alerts_silenced"`
	SilenceID      string `json:"silence_id,omitempty"`
}

// AppMaintenanceDomain is one domain in AppMaintenanceResource.
type AppMaintenanceDomain struct {
	DomainMaintenanceResource
	ElapsedSeconds int64 `json:"elapsed_seconds,omitempty"`
}

// AppMaintenanceResource is GET/PUT/DELETE /api/v1/apps/{name}/maintenance.
type AppMaintenanceResource struct {
	App     string                 `json:"app"`
	Enabled bool                   `json:"enabled"`
	All     bool                   `json:"all"`
	Total   int                    `json:"total_domains"`
	Active  int                    `json:"active_domains"`
	Domains []AppMaintenanceDomain `json:"domains"`
}

// FleetMaintenanceEntry is one domain in GET /api/v1/maintenance/domains.
type FleetMaintenanceEntry struct {
	App string `json:"app"`
	DomainMaintenanceResource
	ElapsedSeconds int64 `json:"elapsed_seconds"`
}

// FleetMaintenanceResource is GET /api/v1/maintenance/domains.
type FleetMaintenanceResource struct {
	Items                 []FleetMaintenanceEntry `json:"items"`
	MaxDurationSeconds    int64                   `json:"max_duration_seconds"`
	AttentionAfterSeconds int64                   `json:"attention_after_seconds"`
}

// MaintenancePreviewResource is POST /api/v1/maintenance/preview.
type MaintenancePreviewResource struct {
	HTML       string `json:"html"`
	Status     int    `json:"status"`
	RetryAfter string `json:"retry_after"`
}

// SetDomainMaintenanceRequest is PUT .../maintenance's optional body.
type SetDomainMaintenanceRequest struct {
	Title             string   `json:"title,omitempty"`
	Message           string   `json:"message,omitempty"`
	RetryAfterSeconds int      `json:"retry_after_seconds,omitempty"`
	Until             string   `json:"until,omitempty"`
	Bypass            []string `json:"bypass,omitempty"`
	BypassHealthCheck *bool    `json:"bypass_health_check,omitempty"`
	// MaxDurationSeconds nil takes the server default, 0 means no limit.
	MaxDurationSeconds *int `json:"max_duration_seconds,omitempty"`
}

// DomainTLSCertResource mirrors internal/api's domainTLSCertResource
// (internal/api/domain_tls_cert.go): GET/PUT/DELETE
// /api/v1/apps/{name}/domains/{domain}/tls-cert's wire shape. Neither
// the certificate nor the private key ever appears here.
type DomainTLSCertResource struct {
	Domain     string `json:"domain"`
	Enabled    bool   `json:"enabled"`
	UploadedAt string `json:"uploaded_at,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	// Warnings are set by an upload that was accepted with reservations.
	Warnings []string `json:"warnings,omitempty"`
}

// SetDomainTLSCertRequest mirrors internal/api's
// setDomainTLSCertRequest: both fields are required every call, there is
// no "leave the current certificate unchanged" partial-update case.
type SetDomainTLSCertRequest struct {
	Cert string `json:"cert"`
	Key  string `json:"key"`
}

// DomainWAFResource mirrors internal/api's domainWAFResource
// (internal/api/domain_waf.go): GET/PUT/DELETE
// /api/v1/apps/{name}/domains/{domain}/waf's wire shape.
type DomainWAFResource struct {
	Domain           string `json:"domain"`
	WAFEnabled       bool   `json:"waf_enabled"`
	WAFMode          string `json:"waf_mode"`
	RateLimitEnabled bool   `json:"rate_limit_enabled"`
	RateLimitRPS     int    `json:"rate_limit_rps"`
	RateLimitBurst   int    `json:"rate_limit_burst"`
	ExcludedRuleIDs  []int  `json:"excluded_rule_ids"`
}

// SetDomainWAFRequest mirrors internal/api's setDomainWAFRequest.
// WAFMode empty defaults server-side to "detect". RateLimitRPS 0 means
// rate limiting is off, independent of WAFEnabled.
type SetDomainWAFRequest struct {
	WAFEnabled     bool   `json:"waf_enabled"`
	WAFMode        string `json:"waf_mode,omitempty"`
	RateLimitRPS   int    `json:"rate_limit_rps"`
	RateLimitBurst int    `json:"rate_limit_burst"`
	// ExcludedRuleIDs replaces the excluded rules; nil keeps the saved ones.
	ExcludedRuleIDs *[]int `json:"excluded_rule_ids,omitempty"`
}

// DomainAuthGateResource mirrors internal/api's domainAuthGateResource.
type DomainAuthGateResource struct {
	Domain                string   `json:"domain"`
	Configured            bool     `json:"configured"`
	Enabled               bool     `json:"enabled"`
	AuthURL               string   `json:"auth_url"`
	CheckPath             string   `json:"check_path"`
	CopyHeaders           []string `json:"copy_headers"`
	TimeoutSeconds        int      `json:"timeout_seconds"`
	DefaultTimeoutSeconds int      `json:"default_timeout_seconds"`
	UpdatedAt             string   `json:"updated_at,omitempty"`
	// Provider is "external" or "builtin"; Allow only applies to builtin.
	Provider         string         `json:"provider"`
	Allow            []AuthGateRule `json:"allow"`
	LiveSessions     int            `json:"live_sessions"`
	BuiltinAvailable bool           `json:"builtin_available"`
}

// AuthGateRule is one built-in gate allow rule; Label is the email, team
// name or role name.
type AuthGateRule struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Label   string `json:"label,omitempty"`
}

// AuthGateEvent mirrors internal/api's authGateEventResource.
type AuthGateEvent struct {
	At        string `json:"at"`
	UserID    string `json:"user_id"`
	UserEmail string `json:"user_email"`
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
	IP        string `json:"ip"`
	Count     int    `json:"count"`
}

// AuthGateEventsResponse mirrors internal/api's authGateEventsResponse.
type AuthGateEventsResponse struct {
	Domain string          `json:"domain"`
	Since  string          `json:"since"`
	Events []AuthGateEvent `json:"events"`
}

// AuthGateSessionsRevoked mirrors internal/api's gateSessionsRevokedResponse.
type AuthGateSessionsRevoked struct {
	Domain  string `json:"domain"`
	Revoked int64  `json:"revoked"`
}

// SetDomainAuthGateRequest mirrors internal/api's setDomainAuthGateRequest.
// TimeoutSeconds 0 uses the server's APP_AUTH_GATE_TIMEOUT default.
type SetDomainAuthGateRequest struct {
	Enabled        bool           `json:"enabled"`
	AuthURL        string         `json:"auth_url"`
	CheckPath      string         `json:"check_path"`
	CopyHeaders    []string       `json:"copy_headers"`
	TimeoutSeconds int            `json:"timeout_seconds"`
	Provider       string         `json:"provider,omitempty"`
	Allow          []AuthGateRule `json:"allow,omitempty"`
}

// DNSRecordResource mirrors internal/api's dnsRecordResource
// (internal/api/dns_records.go): one A/AAAA/CNAME/TXT/MX/SRV/CAA record,
// used both in GET .../dns-records's own Records list and as the
// request body shape for create/update/delete.
type DNSRecordResource struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Value      string `json:"value"`
	TTLSeconds int    `json:"ttl_seconds"`
	Status     string `json:"status,omitempty"`
}

// DNSRecordsResponse mirrors internal/api's dnsRecordsResponse: GET/
// POST/PUT/DELETE .../dns-records all return this same shape, so the
// caller always sees the zone's full, current record list.
type DNSRecordsResponse struct {
	Domain   string              `json:"domain"`
	Provider string              `json:"provider"`
	Zone     string              `json:"zone"`
	Records  []DNSRecordResource `json:"records"`
}

// UpdateDNSRecordRequest mirrors internal/api's updateDNSRecordRequest:
// PUT .../dns-records's body. Original must exactly match an existing
// record (name, type, and value all identical); Record is what it
// becomes.
type UpdateDNSRecordRequest struct {
	Original DNSRecordResource `json:"original"`
	Record   DNSRecordResource `json:"record"`
}

// DomainRedirectResource mirrors internal/api's domainRedirectResource
// (internal/api/domain_redirect.go): GET/PUT/DELETE
// /api/v1/apps/{name}/domains/{domain}/redirect's wire shape.
type DomainRedirectResource struct {
	Domain     string `json:"domain"`
	Enabled    bool   `json:"enabled"`
	TargetURL  string `json:"target_url,omitempty"`
	StatusCode int    `json:"status_code"`
}

// SetDomainRedirectRequest mirrors internal/api's
// setDomainRedirectRequest. StatusCode 0 defaults server-side to 301
// (permanent).
type SetDomainRedirectRequest struct {
	TargetURL  string `json:"target_url"`
	StatusCode int    `json:"status_code,omitempty"`
}

// DomainErrorPageEntry mirrors internal/api's domainErrorPageEntry: one
// status-code-to-body mapping.
type DomainErrorPageEntry struct {
	StatusCode int    `json:"status_code"`
	Body       string `json:"body"`
}

// DomainErrorPagesResource mirrors internal/api's
// domainErrorPagesResource (internal/api/domain_error_pages.go):
// GET/PUT/DELETE /api/v1/apps/{name}/domains/{domain}/error-pages's wire
// shape.
type DomainErrorPagesResource struct {
	Domain string                 `json:"domain"`
	Pages  []DomainErrorPageEntry `json:"pages"`
}

// SetDomainErrorPageRequest mirrors internal/api's
// setDomainErrorPageRequest: one status-code-to-body upsert at a time.
type SetDomainErrorPageRequest struct {
	StatusCode int    `json:"status_code"`
	Body       string `json:"body"`
}

// DomainCheckResource mirrors internal/api's domainCheckResponse
// (internal/api/domain_check.go): GET
// /api/v1/apps/{name}/domains/{domain}/check's wire shape.
type DomainCheckResource struct {
	Domain        string   `json:"domain"`
	ExpectedHost  string   `json:"expected_host,omitempty"`
	HostInferred  bool     `json:"host_inferred,omitempty"`
	Resolved      bool     `json:"resolved"`
	ResolvedHosts []string `json:"resolved_hosts,omitempty"`
	Status        string   `json:"status"`
	ExpectedIPv4  []string `json:"expected_ipv4,omitempty"`
	ExpectedIPv6  []string `json:"expected_ipv6,omitempty"`
	// ExpectedPrivate is true when the node address is private/LAN.
	ExpectedPrivate bool `json:"expected_private,omitempty"`
	// Challenge is "http-01" or "dns-01-required".
	Challenge   string       `json:"challenge,omitempty"`
	DNSProvider string       `json:"dns_provider,omitempty"`
	ACMEFailure *ACMEFailure `json:"acme_failure,omitempty"`
	// Authoritative, Public and Local are the answers of the zone's name
	// servers, public resolvers and this host's resolver.
	Authoritative []DNSSource `json:"authoritative,omitempty"`
	Public        []DNSSource `json:"public,omitempty"`
	Local         []DNSSource `json:"local,omitempty"`
	Verdict       string      `json:"verdict,omitempty"`
	LocalStale    bool        `json:"local_stale,omitempty"`
	RetryAt       string      `json:"retry_at,omitempty"`
	Escalated     bool        `json:"escalated,omitempty"`
	FlushCommand  string      `json:"flush_command,omitempty"`
	Hints         []DNSHint   `json:"hints,omitempty"`
	Zone          string      `json:"zone,omitempty"`
	// NameserverProvider is cloudflare, route53, other or unknown.
	NameserverProvider string `json:"nameserver_provider,omitempty"`
}

// DNSSource is one resolver's answer in a domain check.
type DNSSource struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses,omitempty"`
	TTL       uint32   `json:"ttl,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// DNSHint is one piece of DNS guidance in a domain check.
type DNSHint struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ACMEFailure mirrors internal/api's acmeFailureResource.
type ACMEFailure struct {
	Error   string `json:"error"`
	Renewal bool   `json:"renewal"`
	At      string `json:"at"`
	Reason  string `json:"reason"`
	Action  string `json:"action"`
}

// IngressConnectivityPort is one probed ingress port.
type IngressConnectivityPort struct {
	Port      int    `json:"port"`
	Address   string `json:"address"`
	Reachable bool   `json:"reachable"`
}

// IngressConnectivity mirrors internal/api's ingressConnectivityResource.
type IngressConnectivity struct {
	Host           string                    `json:"host,omitempty"`
	HostInferred   bool                      `json:"host_inferred,omitempty"`
	Addresses      []string                  `json:"addresses"`
	Private        bool                      `json:"private"`
	Ports          []IngressConnectivityPort `json:"ports"`
	HTTP01Possible bool                      `json:"http01_possible"`
	DNSProvider    string                    `json:"dns_provider"`
	Guidance       string                    `json:"guidance"`
}

// EnvironmentDomainSet is one environment's domain set for an app.
type EnvironmentDomainSet struct {
	EnvironmentID string   `json:"environment_id"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Active        bool     `json:"active"`
	Domains       []string `json:"domains"`
}

// AppEnvironmentDomains mirrors internal/api's appEnvironmentDomainsResource.
type AppEnvironmentDomains struct {
	App                 string                        `json:"app"`
	ActiveEnvironmentID string                        `json:"active_environment_id,omitempty"`
	DefaultDomains      []string                      `json:"default_domains"`
	RoutedDomains       []string                      `json:"routed_domains"`
	Environments        []EnvironmentDomainSet        `json:"environments"`
	Reachability        map[string]DomainReachability `json:"reachability,omitempty"`
}

// CloneAppRequest mirrors internal/api's cloneAppRequest
// (internal/api/apps_clone.go): POST /api/v1/apps/{name}/clone's
// request body.
type CloneAppRequest struct {
	NewName       string `json:"new_name"`
	CopySecrets   bool   `json:"copy_secrets,omitempty"`
	Domains       string `json:"domains,omitempty"`
	DomainSuffix  string `json:"domain_suffix,omitempty"`
	EnvironmentID string `json:"environment_id,omitempty"`
	CopyData      bool   `json:"copy_data,omitempty"`
}

// ImageResource mirrors internal/api's imageResource
// (internal/api/images.go): one element of GET
// /api/v1/apps/{name}/images's wire shape.
type ImageResource struct {
	Tag       string    `json:"tag"`
	CreatedAt time.Time `json:"created_at"`
}

// BackupHistoryResource mirrors internal/api's backupHistoryResource
// (internal/api/backups.go). ServiceName/VolumeName are set instead of
// DatabaseName for an app service volume backup, never alongside it.
type BackupHistoryResource struct {
	ID             string `json:"id"`
	ResourceKind   string `json:"resource_kind"`
	DatabaseName   string `json:"database_name,omitempty"`
	ServiceName    string `json:"service_name,omitempty"`
	VolumeName     string `json:"volume_name,omitempty"`
	TargetID       string `json:"target_id"`
	ObjectKey      string `json:"object_key"`
	SizeBytes      int64  `json:"size_bytes"`
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
	FailureKind    string `json:"failure_kind,omitempty"`
	Guidance       string `json:"guidance,omitempty"`
	StartedAt      string `json:"started_at"`
	FinishedAt     string `json:"finished_at,omitempty"`
	ChecksumSHA256 string `json:"checksum_sha256,omitempty"`
	Label          string `json:"label,omitempty"`
	Pinned         bool   `json:"pinned,omitempty"`
	// Contents lists the logical databases held; empty on a SQL engine means main database only.
	Contents []BackupContent `json:"contents,omitempty"`
	// Empty is true when a succeeded volume backup held no files.
	Empty bool `json:"empty,omitempty"`
}

// BackupVerificationResource mirrors internal/api's
// backupVerificationResource (internal/api/backup_verify.go).
type BackupVerificationResource struct {
	ID              string `json:"id"`
	BackupHistoryID string `json:"backup_history_id"`
	Status          string `json:"status"`
	ChecksumMatch   bool   `json:"checksum_match"`
	SizeMatch       bool   `json:"size_match"`
	FormatValid     bool   `json:"format_valid"`
	DownloadedBytes int64  `json:"downloaded_bytes"`
	Error           string `json:"error,omitempty"`
	CheckedBy       string `json:"checked_by,omitempty"`
	StartedAt       string `json:"started_at"`
	FinishedAt      string `json:"finished_at,omitempty"`
}

// TriggerBackupRequest mirrors internal/api's triggerBackupRequest.
type TriggerBackupRequest struct {
	TargetID string `json:"target_id"`
	Label    string `json:"label,omitempty"`
}

// BackupScheduleResource mirrors internal/api's backupScheduleResource
// (internal/api/backups.go): PUT/DELETE .../backup-schedule only ever
// touch these three fields, never the full database resource.
type BackupScheduleResource struct {
	DatabaseName string `json:"database_name"`
	TargetID     string `json:"target_id,omitempty"`
	Schedule     string `json:"schedule,omitempty"`
	Retain       int    `json:"retain,omitempty"`
	RetainDays   int    `json:"retain_days,omitempty"`
	Timezone     string `json:"timezone,omitempty"`
	Paused       bool   `json:"paused,omitempty"`
}

// SetBackupScheduleRequest mirrors internal/api's setBackupScheduleRequest.
type SetBackupScheduleRequest struct {
	TargetID   string `json:"target_id"`
	Schedule   string `json:"schedule"`
	Retain     int    `json:"retain,omitempty"`
	RetainDays int    `json:"retain_days,omitempty"`
	Timezone   string `json:"timezone,omitempty"`
	// KeepRetention stops a zero Retain being replaced by the server default.
	KeepRetention bool `json:"keep_retention,omitempty"`
}

// ListBackupsOptions is ListBackups' pagination input, mirroring the
// server's ?limit/?before query params. Zero values omit the param
// (Limit <= 0 uses the server default, Before == "" is the first page).
type ListBackupsOptions struct {
	Limit  int
	Before string
}

// WebhookDeliveryResource mirrors internal/api's webhookDeliveryResource
// (internal/api/webhook_deliveries.go): one recorded inbound
// git-provider webhook request.
type WebhookDeliveryResource struct {
	ID               string    `json:"id"`
	ServiceName      string    `json:"service_name"`
	Provider         string    `json:"provider"`
	EventType        string    `json:"event_type"`
	SignatureValid   bool      `json:"signature_valid"`
	Matched          bool      `json:"matched"`
	StatusCode       int       `json:"status_code"`
	Payload          string    `json:"payload"`
	PayloadTruncated bool      `json:"payload_truncated"`
	Error            string    `json:"error,omitempty"`
	Note             string    `json:"note,omitempty"`
	ReceivedAt       time.Time `json:"received_at"`
}

// ListWebhookDeliveriesOptions is ListWebhookDeliveries' pagination
// input, the same shape ListBackupsOptions establishes.
type ListWebhookDeliveriesOptions struct {
	Limit  int
	Before string
}

// ReplayWebhookDeliveryResult mirrors internal/api's
// replayWebhookDeliveryResult: the status/message a replayed delivery's
// re-run processing produced.
type ReplayWebhookDeliveryResult struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

// DeployCompareSide mirrors internal/api's deployCompareSide
// (internal/api/deploy_compare.go): one side of a deploy comparison.
// IsCurrent true and DeployID empty means this side is the app's current
// live desired state, not a stored attempt.
type DeployCompareSide struct {
	DeployID    string     `json:"deploy_id,omitempty"`
	IsCurrent   bool       `json:"is_current"`
	Image       string     `json:"image"`
	ImageDigest string     `json:"image_digest,omitempty"`
	CommitSHA   string     `json:"commit_sha,omitempty"`
	Source      string     `json:"source,omitempty"`
	Status      string     `json:"status,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
}

// DeployCompareField mirrors internal/api's deployCompareField: one
// field that differs between From and To.
type DeployCompareField struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// DeployCompareResource mirrors internal/api's deployCompareResource,
// GET /api/v1/apps/{name}/deploys/compare's response.
// UnsnapshottedFields and Note are the honest limitation this task's own
// design note requires: deploy_attempts never snapshotted env/resources/
// domains/etc per attempt, so those cannot be diffed across past deploys,
// only reported as not tracked.
type DeployCompareResource struct {
	ServiceName         string                   `json:"service_name"`
	From                DeployCompareSide        `json:"from"`
	To                  DeployCompareSide        `json:"to"`
	Changes             []DeployCompareField     `json:"changes"`
	EnvChanges          []DeployCompareEnvChange `json:"env_changes,omitempty"`
	Commits             []GitCommitSummary       `json:"commits"`
	CommitsNote         string                   `json:"commits_note,omitempty"`
	UnsnapshottedFields []string                 `json:"unsnapshotted_fields"`
	Note                string                   `json:"note"`
	DeployCompareChanges
}

// DeployCompareEnvChange is one env var key that differs between two deploys.
type DeployCompareEnvChange struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
}

// GitCommitSummary is one commit listed between two deploys.
type GitCommitSummary struct {
	SHA        string    `json:"sha"`
	Message    string    `json:"message"`
	Author     string    `json:"author"`
	AuthoredAt time.Time `json:"authored_at"`
	URL        string    `json:"url,omitempty"`
}

// ReleaseNoteEntry is one commit line in a release notes group.
type ReleaseNoteEntry struct {
	SHA     string `json:"sha"`
	Scope   string `json:"scope,omitempty"`
	Summary string `json:"summary"`
	Author  string `json:"author,omitempty"`
	URL     string `json:"url,omitempty"`
}

// ReleaseNoteGroup is the commits of one conventional-commit type.
type ReleaseNoteGroup struct {
	Key     string             `json:"key"`
	Title   string             `json:"title"`
	Entries []ReleaseNoteEntry `json:"entries"`
}

// ReleaseNotesResource mirrors GET /api/v1/apps/{name}/deploys/release-notes.
type ReleaseNotesResource struct {
	ServiceName string             `json:"service_name"`
	From        DeployCompareSide  `json:"from"`
	To          DeployCompareSide  `json:"to"`
	Commits     []GitCommitSummary `json:"commits"`
	Groups      []ReleaseNoteGroup `json:"groups"`
	Markdown    string             `json:"markdown"`
	Note        string             `json:"note,omitempty"`
}

// PromotePreviewSide mirrors internal/api's promotePreviewSide
// (internal/api/promote.go): one side of a promotion preview, always
// live desired state (there is no DeployID/CommitSHA/Status to show).
type PromotePreviewSide struct {
	AppName     string `json:"app_name"`
	Image       string `json:"image"`
	ImageDigest string `json:"image_digest,omitempty"`
}

// PromotePreviewResource mirrors internal/api's promotePreviewResource,
// GET /api/v1/apps/{name}/promote/preview's response.
type PromotePreviewResource struct {
	SourceApp           string               `json:"source_app"`
	TargetApp           string               `json:"target_app"`
	Environment         EnvironmentResource  `json:"environment"`
	From                PromotePreviewSide   `json:"from"`
	To                  PromotePreviewSide   `json:"to"`
	Changes             []DeployCompareField `json:"changes"`
	UnsnapshottedFields []string             `json:"unsnapshotted_fields"`
	Note                string               `json:"note"`
	Diff                PromoteDiff          `json:"diff"`
	Blockers            []string             `json:"blockers"`
	NeedsConfirmation   bool                 `json:"needs_confirmation"`
	Frozen              bool                 `json:"frozen"`
	FreezeReason        string               `json:"freeze_reason,omitempty"`
	// Soak is set only when a minimum healthy time is configured.
	Soak *PromoteSoak `json:"soak,omitempty"`
	// Vulnerabilities is the image's latest finished scan, absent when it has none.
	Vulnerabilities *PromoteVuln `json:"vulnerabilities,omitempty"`
}

// PromoteVuln mirrors internal/api's promoteVuln.
type PromoteVuln struct {
	Scanner   string     `json:"scanner,omitempty"`
	Counts    VulnCounts `json:"counts"`
	Fixable   int        `json:"fixable"`
	Threshold string     `json:"threshold"`
	Blocked   bool       `json:"blocked"`
	Held      bool       `json:"held,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

// PromoteSoak mirrors internal/api's PromoteSoak.
type PromoteSoak struct {
	RequiredSeconds  int64 `json:"required_seconds"`
	HealthySeconds   int64 `json:"healthy_seconds"`
	RemainingSeconds int64 `json:"remaining_seconds"`
	Healthy          bool  `json:"healthy"`
}

// SharedEnvKeyUsage mirrors internal/api's sharedKeyUsage: the apps inheriting
// one shared key. Apps the caller may not read are only counted.
type SharedEnvKeyUsage struct {
	Key        string   `json:"key"`
	Apps       []string `json:"apps"`
	HiddenApps int      `json:"hidden_apps"`
}

// PromoteDiff mirrors internal/api's promoteDiff. Env values are never sent.
type PromoteDiff struct {
	Image        *DeployCompareField `json:"image,omitempty"`
	Replicas     *DeployCompareField `json:"replicas,omitempty"`
	Resources    *DeployCompareField `json:"resources,omitempty"`
	Health       *DeployCompareField `json:"health,omitempty"`
	EnvAdded     []string            `json:"env_added"`
	EnvRemoved   []string            `json:"env_removed"`
	EnvChanged   []string            `json:"env_changed"`
	SecretsAdded []string            `json:"secret_keys_added"`
	SecretsGone  []string            `json:"secret_keys_removed"`
	Untouched    []string            `json:"untouched"`
}

// PromoteAppRequest mirrors internal/api's promoteTriggerRequest:
// POST /api/v1/apps/{name}/promote's body. Target is optional, the same
// "auto-discover the sole candidate, or disambiguate" contract
// PromotePreview's own Target query param has.
type PromoteAppRequest struct {
	To         string `json:"to"`
	Target     string `json:"target,omitempty"`
	Confirm    bool   `json:"confirm,omitempty"`
	IncludeEnv bool   `json:"include_env,omitempty"`
	Force      bool   `json:"force,omitempty"`
	// OverrideSoak promotes before the minimum healthy time passed; it is audited.
	OverrideSoak bool `json:"override_soak,omitempty"`
	// ReleaseID promotes that release of the source app instead of its bound one.
	ReleaseID string `json:"release_id,omitempty"`
	// OverrideFreeze and OverrideReason bypass an active deploy freeze window.
	OverrideFreeze bool   `json:"override_freeze,omitempty"`
	OverrideReason string `json:"override_reason,omitempty"`
	// RunAt (RFC 3339) schedules the promotion instead of running it now.
	RunAt string `json:"run_at,omitempty"`
}

// RestoreHistoryResource mirrors internal/api's restoreHistoryResource
// (internal/api/restore.go). ServiceName/VolumeName mirror
// BackupHistoryResource's own identical fields above.
type RestoreHistoryResource struct {
	ID              string `json:"id"`
	DatabaseName    string `json:"database_name,omitempty"`
	ServiceName     string `json:"service_name,omitempty"`
	VolumeName      string `json:"volume_name,omitempty"`
	BackupHistoryID string `json:"backup_history_id"`
	Status          string `json:"status"`
	Error           string `json:"error,omitempty"`
	StartedAt       string `json:"started_at"`
	FinishedAt      string `json:"finished_at,omitempty"`
	// PausedApps lists the apps a restore with PauseApps stops while it runs.
	PausedApps []string `json:"paused_apps,omitempty"`
}

// TriggerRestoreRequest mirrors internal/api's triggerRestoreRequest.
type TriggerRestoreRequest struct {
	BackupID     string   `json:"backup_id"`
	SafetyBackup bool     `json:"safety_backup,omitempty"`
	Databases    []string `json:"databases,omitempty"`
	PauseApps    bool     `json:"pause_apps,omitempty"`
}

// PITRStatusResource mirrors internal/api's pitrStatusResource
// (internal/api/pitr.go): GET /api/v1/databases/{name}/pitr.
type PITRStatusResource struct {
	Engine string `json:"engine,omitempty"`
	// RestoreMode is "in_place" (Postgres) or "new_database" (MySQL, MariaDB).
	RestoreMode string `json:"restore_mode,omitempty"`
	// RestoreModes lists every mode a restore of this database accepts.
	RestoreModes  []string `json:"restore_modes,omitempty"`
	Enabled       bool     `json:"enabled"`
	EnabledAt     string   `json:"enabled_at,omitempty"`
	HasBaseBackup bool     `json:"has_base_backup"`
	WindowStart   string   `json:"window_start,omitempty"`
	WindowEnd     string   `json:"window_end,omitempty"`
	WindowError   string   `json:"window_error,omitempty"`
	// BaseBackupSchedule is the independent base backup cron, empty when a
	// base backup follows each scheduled dump.
	BaseBackupSchedule string `json:"base_backup_schedule,omitempty"`
	BaseBackupTargetID string `json:"base_backup_target_id,omitempty"`
	// WALShip is the last shipping outcome of the WAL archive to the backup
	// target; nil until a pass has run.
	WALShip *WALShipResource `json:"wal_ship,omitempty"`
}

// PITRBaseBackupScheduleRequest mirrors internal/api's enablePITRRequest.
type PITRBaseBackupScheduleRequest struct {
	BaseBackupSchedule *string `json:"base_backup_schedule,omitempty"`
	BaseBackupTargetID string  `json:"base_backup_target_id,omitempty"`
}

// WALShipResource mirrors internal/api's walShipResource.
type WALShipResource struct {
	LastAttemptAt string `json:"last_attempt_at,omitempty"`
	LastSuccessAt string `json:"last_success_at,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	Shipped       int    `json:"shipped"`
	TargetID      string `json:"target_id,omitempty"`
}

// BaseBackupHistoryResource mirrors internal/api's
// baseBackupHistoryResource: GET/POST .../base-backups.
type BaseBackupHistoryResource struct {
	ID           string `json:"id"`
	DatabaseName string `json:"database_name"`
	TargetID     string `json:"target_id"`
	LSN          string `json:"lsn,omitempty"`
	SizeBytes    int64  `json:"size_bytes"`
	Status       string `json:"status"`
	Error        string `json:"error,omitempty"`
	StartedAt    string `json:"started_at"`
	FinishedAt   string `json:"finished_at,omitempty"`
}

// TriggerBaseBackupRequest mirrors internal/api's
// triggerBaseBackupRequest.
type TriggerBaseBackupRequest struct {
	TargetID string `json:"target_id"`
}

// PITRRestoreHistoryResource mirrors internal/api's
// pitrRestoreHistoryResource: GET/POST .../pitr-restore(s).
type PITRRestoreHistoryResource struct {
	ID                  string `json:"id"`
	DatabaseName        string `json:"database_name"`
	BaseBackupHistoryID string `json:"base_backup_history_id"`
	TargetTimestamp     string `json:"target_timestamp"`
	Status              string `json:"status"`
	Error               string `json:"error,omitempty"`
	StartedAt           string `json:"started_at"`
	FinishedAt          string `json:"finished_at,omitempty"`
}

// TriggerPITRRestoreRequest mirrors internal/api's
// triggerPITRRestoreRequest.
type TriggerPITRRestoreRequest struct {
	BaseBackupID string `json:"base_backup_id"`
	TargetTime   string `json:"target_time"`
	RestoreAs    string `json:"restore_as,omitempty"`
}

// VolumeBackupScheduleResource mirrors internal/api's
// volumeBackupScheduleResource (internal/api/app_volume_backups.go).
type VolumeBackupScheduleResource struct {
	ServiceName string `json:"service_name"`
	VolumeName  string `json:"volume_name"`
	TargetID    string `json:"target_id,omitempty"`
	Schedule    string `json:"schedule,omitempty"`
	Timezone    string `json:"timezone,omitempty"`
	Retain      int    `json:"retain,omitempty"`
	RetainDays  int    `json:"retain_days,omitempty"`
	SqlitePath  string `json:"sqlite_path,omitempty"`
	Paused      bool   `json:"paused,omitempty"`

	Continuous                bool   `json:"continuous,omitempty"`
	ContinuousIntervalSeconds int    `json:"continuous_interval_seconds,omitempty"`
	ContinuousLastCopyAt      string `json:"continuous_last_copy_at,omitempty"`
	ContinuousLastBytes       int64  `json:"continuous_last_bytes,omitempty"`
	ContinuousLastError       string `json:"continuous_last_error,omitempty"`
}

// SetVolumeBackupScheduleRequest mirrors internal/api's
// setVolumeBackupScheduleRequest.
type SetVolumeBackupScheduleRequest struct {
	TargetID   string `json:"target_id"`
	Schedule   string `json:"schedule"`
	Retain     int    `json:"retain,omitempty"`
	RetainDays int    `json:"retain_days,omitempty"`
	SqlitePath string `json:"sqlite_path,omitempty"`
	Continuous *bool  `json:"continuous,omitempty"`
	// Timezone left out keeps the current zone; empty is UTC.
	Timezone *string `json:"timezone,omitempty"`
	// KeepRetention stops a zero Retain being replaced by the server default.
	KeepRetention bool `json:"keep_retention,omitempty"`
}

// CloneRestoreResource mirrors internal/api's cloneRestoreResource
// (internal/api/database_clone_restore.go): one "restore as new database"
// attempt.
type CloneRestoreResource struct {
	ID                 string `json:"id"`
	SourceDatabaseName string `json:"source_database_name"`
	NewDatabaseName    string `json:"new_database_name"`
	BackupHistoryID    string `json:"backup_history_id"`
	Status             string `json:"status"`
	Error              string `json:"error,omitempty"`
	StartedAt          string `json:"started_at"`
	FinishedAt         string `json:"finished_at,omitempty"`
}

// TriggerCloneRestoreRequest mirrors internal/api's cloneRestoreRequest.
type TriggerCloneRestoreRequest struct {
	BackupID  string            `json:"backup_id"`
	NewName   string            `json:"new_name"`
	Version   string            `json:"version,omitempty"`
	ProjectID string            `json:"project_id,omitempty"`
	Resources *ServiceResources `json:"resources,omitempty"`
	// AllDatabases also copies the other databases and the logins the backup holds.
	AllDatabases bool `json:"all_databases,omitempty"`
}

// CreateDatabaseBranchRequest mirrors internal/api's databaseBranchRequest.
type CreateDatabaseBranchRequest struct {
	Name      string `json:"name"`
	BackupID  string `json:"backup_id,omitempty"`
	At        string `json:"at,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
}

// DatabaseBranchResource mirrors internal/api's databaseBranchResource.
type DatabaseBranchResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	BranchedFrom string `json:"branched_from"`
	BackupID     string `json:"backup_id,omitempty"`
	At           string `json:"at,omitempty"`
	Status       string `json:"status"`
}

// VolumeCloneRestoreResource mirrors internal/api's
// volumeCloneRestoreResource (internal/api/app_volume_clone_restore.go):
// one "restore as new volume" attempt.
type VolumeCloneRestoreResource struct {
	ID                string `json:"id"`
	SourceServiceName string `json:"source_service_name"`
	SourceVolumeName  string `json:"source_volume_name"`
	NewVolumeName     string `json:"new_volume_name"`
	BackupHistoryID   string `json:"backup_history_id"`
	Status            string `json:"status"`
	Error             string `json:"error,omitempty"`
	StartedAt         string `json:"started_at"`
	FinishedAt        string `json:"finished_at,omitempty"`
}

// TriggerVolumeCloneRestoreRequest mirrors internal/api's
// volumeCloneRestoreRequest.
type TriggerVolumeCloneRestoreRequest struct {
	BackupID      string `json:"backup_id"`
	NewVolumeName string `json:"new_volume_name,omitempty"`
}

// SetAppNodeRequest mirrors internal/api's setAppNodeRequest. An empty
// NodeID moves the app back to the control plane's own local node.
type SetAppNodeRequest struct {
	NodeID string `json:"node_id"`
}

// MoveAppWithVolumesRequest mirrors internal/api's
// moveAppWithVolumesRequest, the same node_id shape SetAppNodeRequest
// establishes.
type MoveAppWithVolumesRequest struct {
	NodeID string `json:"node_id"`
}

// AppVolumeMoveStepResource mirrors internal/api's
// appVolumeMoveStepResource (apps_move_with_volumes.go).
type AppVolumeMoveStepResource struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// AppVolumeMoveResource mirrors internal/api's appVolumeMoveResource: one
// "move this app to another node, taking its volumes with it" attempt.
// MoveAppWithVolumes always returns this shape regardless of status code:
// 200 means it already finished (an app with no volumes, or already on the
// target node), 202 means Status is "running" and the caller should poll
// GetAppVolumeMove until it isn't.
type AppVolumeMoveResource struct {
	ID          string                      `json:"id"`
	ServiceName string                      `json:"service_name"`
	FromNodeID  string                      `json:"from_node_id"`
	ToNodeID    string                      `json:"to_node_id"`
	Status      string                      `json:"status"`
	Error       string                      `json:"error,omitempty"`
	Steps       []AppVolumeMoveStepResource `json:"steps"`
	StartedAt   string                      `json:"started_at"`
	FinishedAt  string                      `json:"finished_at,omitempty"`
}

// OnboardingStateResource mirrors internal/api's onboardingStateResource
// (internal/api/onboarding.go).
type OnboardingStateResource struct {
	Completed   bool              `json:"completed"`
	CurrentStep string            `json:"current_step,omitempty"`
	Steps       map[string]string `json:"steps,omitempty"`
}

// SessionInfoResource mirrors internal/api's sessionInfoResponse
// (internal/api/account.go)'s wire shape. GetSession below sends this
// over a plain bearer-token request, which handleGetSession's own doc
// comment says it will never honor ("deliberately not requireAbility: a
// bearer token has no session of its own to report on").
type SessionInfoResource struct {
	Username  string `json:"username"`
	ExpiresAt string `json:"expires_at"`
}

// WhoamiResource mirrors internal/api's whoamiResponse (internal/api/whoami.go).
type WhoamiResource struct {
	Kind      string   `json:"kind"`
	Name      string   `json:"name"`
	Abilities []string `json:"abilities"`
	ExpiresAt string   `json:"expires_at"`
	TokenID   string   `json:"token_id,omitempty"`
	// ConfirmDestructive asks agent clients to refuse destructive tools they cannot ask a person about.
	ConfirmDestructive bool `json:"confirm_destructive,omitempty"`
}

// RotatedToken mirrors internal/api rotateTokenResponse; Token is the new secret, shown once.
type RotatedToken struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	Token              string     `json:"token"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	Replaces           string     `json:"replaces"`
	PreviousValidUntil *time.Time `json:"previous_valid_until"`
}

// MyAccessResource mirrors internal/api's myAccessResponse (account_access.go).
type MyAccessResource struct {
	Kind            string               `json:"kind"`
	Name            string               `json:"name"`
	Tier            string               `json:"tier"`
	Abilities       []string             `json:"abilities"`
	Teams           []MyAccessTeam       `json:"teams"`
	LinkedProviders []string             `json:"linked_providers"`
	Policies        []MyAccessPolicy     `json:"policies"`
	Capabilities    []MyAccessCapability `json:"capabilities"`
}

// MyAccessTeam is one team membership in MyAccessResource.
type MyAccessTeam struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

// MyAccessPolicy is one attached IAM policy in MyAccessResource.
type MyAccessPolicy struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// MyAccessCapability is one area the caller can or cannot manage.
type MyAccessCapability struct {
	Key             string `json:"key"`
	Allowed         bool   `json:"allowed"`
	RequiredAbility string `json:"required_ability"`
	Reason          string `json:"reason"`
}

// SessionLinkResource mirrors internal/api's mintSessionLinkResponse
// (internal/api/session_links.go): Token is a one-time secret, URL is
// the same token already embedded in a ready-to-open login link.
type SessionLinkResource struct {
	Token string `json:"token"`
	URL   string `json:"url"`
}

// DatabaseResource mirrors internal/api's databaseResource
// (internal/api/databases.go). NodeID is response-only on update, but
// settable at create time as an explicit placement override, the same
// boundary AppResource's own NodeID field documents.
type DatabaseResource struct {
	Name string `json:"name"`
	// InstanceID is set by GetDatabase only and differs after a delete and recreate under the same name.
	InstanceID string `json:"instance_id,omitempty"`
	Engine     string `json:"engine"`
	Version    string `json:"version"`
	NodeID     string `json:"node_id,omitempty"`
	// TLS and Auth are request-only create options for Redis, Valkey and KeyDB:
	// tls is required, optional or off; auth is auto or none.
	TLS  string `json:"tls,omitempty"`
	Auth string `json:"auth,omitempty"`
	// AutoPlaced mirrors internal/api's databaseResource.AutoPlaced: see
	// AppResource's identically-named field doc comment.
	AutoPlaced bool `json:"auto_placed,omitempty"`
	// ProjectID mirrors internal/api's databaseResource.ProjectID:
	// response-only, set via PUT /api/v1/databases/{name}/project.
	ProjectID string `json:"project_id,omitempty"`
	// ExistingVolume is request-only: "reuse" or "discard" the data volume a
	// deleted database of the same name left behind.
	ExistingVolume string `json:"existing_volume,omitempty"`
	// Resources and the Backup* fields may be sent at create time and are
	// stored with the record; the dedicated PUT routes still work for a
	// database that exists. ProvisionState is "pending" or "failed" while no
	// container exists yet.
	ProvisionState     string            `json:"provision_state,omitempty"`
	ProvisionReason    string            `json:"provision_reason,omitempty"`
	Resources          *ServiceResources `json:"resources,omitempty"`
	PubliclyAccessible bool              `json:"publicly_accessible,omitempty"`
	PublicPort         int               `json:"public_port,omitempty"`
	PublicBindAddress  string            `json:"public_bind_address,omitempty"`
	BackupTargetID     string            `json:"backup_target_id,omitempty"`
	BackupSchedule     string            `json:"backup_schedule,omitempty"`
	BackupRetain       int               `json:"backup_retain,omitempty"`
	BackupRetainDays   int               `json:"backup_retain_days,omitempty"`
	BackupTimezone     string            `json:"backup_timezone,omitempty"`
	// Suspended is set via POST /api/v1/databases/{name}/stop and
	// .../start (StopDatabase/StartDatabase), the same response-only
	// boundary NodeID/ProjectID already establish.
	Suspended bool `json:"suspended,omitempty"`
	// BackupSkippedAt and BackupSkipReason report the last scheduled backup that was not attempted.
	BackupSkippedAt  string `json:"backup_skipped_at,omitempty"`
	BackupSkipReason string `json:"backup_skip_reason,omitempty"`
	// TLSEnabled mirrors internal/api's databaseResource.TLSEnabled:
	// response-only, computed fresh on every read, true when this
	// database's connection string (DATABASE_URL/REDIS_URL, injected
	// into consuming app containers) is TLS-encrypted.
	TLSEnabled bool `json:"tls_enabled,omitempty"`
	// PoolerEnabled mirrors databaseResource.PoolerEnabled; toggle via .../pooler.
	PoolerEnabled bool `json:"pooler_enabled,omitempty"`
	// Sleeping is response-only: suspended by database sleep.
	Sleeping bool `json:"sleeping,omitempty"`
	// Status is the list response's rollup; other database routes omit it.
	Status *AppStatusSummary `json:"status,omitempty"`
}

// DatabaseEngineResource mirrors internal/api's databaseEngineResource
// (internal/api/database_engines.go): one entry from
// GET /api/v1/database-engines, the dynamic registry backing the
// creation wizard's engine picker.
type DatabaseEngineResource struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	DefaultVersion string `json:"default_version"`
}

// SetDatabaseResourcesRequest mirrors internal/api's
// setDatabaseResourcesRequest.
type SetDatabaseResourcesRequest struct {
	Resources *ServiceResources `json:"resources"`
}

// DatabasePublicAccessResource mirrors internal/api's
// databasePublicAccessResource (internal/api/database_public_access.go):
// PUT/DELETE .../public-access only ever touch these three fields.
type DatabasePublicAccessResource struct {
	DatabaseName       string `json:"database_name"`
	PubliclyAccessible bool   `json:"publicly_accessible"`
	PublicPort         int    `json:"public_port,omitempty"`
	// BindAddress: see SetDatabasePublicAccessRequest's own field doc
	// comment for what this holds.
	BindAddress string `json:"bind_address,omitempty"`
}

// SetDatabasePublicAccessRequest mirrors internal/api's
// setDatabasePublicAccessRequest. Port 0 means auto-assign the next
// free port. BindAddress empty means the server's own default
// ("private", loopback only); "public" opts into every interface.
type SetDatabasePublicAccessRequest struct {
	Port        int    `json:"port,omitempty"`
	BindAddress string `json:"bind_address,omitempty"`
}

// ServiceTemplateListItem mirrors internal/api's serviceTemplateListItem
// (internal/api/service_templates.go): one catalog entry from
// GET /api/v1/service-templates, without the full Compose body.
type ServiceTemplateListItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Slogan      string `json:"slogan"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category"`
	// Tags are the manifest's search and filter slugs.
	Tags                   []string `json:"tags,omitempty"`
	DocumentationURL       string   `json:"documentation_url"`
	RecommendedMemoryBytes int64    `json:"recommended_memory_bytes,omitempty"`
	RequiresGPU            bool     `json:"requires_gpu,omitempty"`
	Verified               bool     `json:"verified"`
	ProvenOn               string   `json:"proven_on,omitempty"`
	ProofStatus            string   `json:"proof_status,omitempty"`
	PassedAt               string   `json:"passed_at,omitempty"`
	ProofAgeDays           int      `json:"proof_age_days,omitempty"`
	ImageBytes             int64    `json:"image_bytes,omitempty"`
	FailReason             string   `json:"fail_reason,omitempty"`
	TemplateFacts
}

// TemplateFacts mirrors internal/api's templateFacts: the marketplace
// facts every catalog entry carries. All fields are optional.
type TemplateFacts struct {
	License      *TemplateLicense      `json:"license,omitempty"`
	Listing      *TemplateListing      `json:"listing,omitempty"`
	Trust        *TemplateTrust        `json:"trust,omitempty"`
	Verification *TemplateVerification `json:"verification,omitempty"`
	Arch         map[string]string     `json:"arch,omitempty"`
	Status       string                `json:"status,omitempty"`
	StatusReason string                `json:"status_reason,omitempty"`
	ReplacedBy   string                `json:"replaced_by,omitempty"`
	Preview      bool                  `json:"preview,omitempty"`
	// NeedsDomain marks an entry reachable only through a domain.
	NeedsDomain bool   `json:"needs_domain,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// TemplateLicense is the stated license and its class.
type TemplateLicense struct {
	SPDX  string `json:"spdx"`
	Class string `json:"class"`
	URL   string `json:"url,omitempty"`
}

// TemplateListing says who stands behind an entry.
type TemplateListing struct {
	By        string `json:"by"`
	VendorOrg string `json:"vendor_org,omitempty"`
}

// TemplateTrust is the composite trust level: listed, verified or verified_signed.
type TemplateTrust struct {
	Level       string `json:"level"`
	EvidenceURL string `json:"evidence_url,omitempty"`
}

// TemplateVerification is the smoke record bound to an image tag.
type TemplateVerification struct {
	Tag    string   `json:"tag"`
	Arches []string `json:"arches"`
	RunURL string   `json:"run_url,omitempty"`
}

// TemplateListFilter narrows ListServiceTemplates server side. Zero value lists everything.
type TemplateListFilter struct {
	LicenseClass   string
	VerifiedOnly   bool
	Arch           string
	HideDeprecated bool
	// NeedsDomain is "true" or "false" to filter on it; empty keeps both.
	NeedsDomain string
	// Tag keeps only templates carrying this tag slug.
	Tag string
}

// ServiceTemplateDetail mirrors internal/api's serviceTemplateDetail:
// GET /api/v1/service-templates/{id}'s response, including the full
// compose.yaml body. Also what a custom template id (ListCustomTemplates
// below) resolves to, through the same endpoint: Category reads
// "Custom" and RecommendedMemoryBytes/RequiresGPU are always zero for
// those, see resolveTemplate's own doc comment
// (internal/api/service_templates.go).
type ServiceTemplateDetail struct {
	ID                     string               `json:"id"`
	Name                   string               `json:"name"`
	Slogan                 string               `json:"slogan"`
	Description            string               `json:"description,omitempty"`
	Category               string               `json:"category"`
	DocumentationURL       string               `json:"documentation_url"`
	Compose                string               `json:"compose"`
	RecommendedMemoryBytes int64                `json:"recommended_memory_bytes,omitempty"`
	RequiresGPU            bool                 `json:"requires_gpu,omitempty"`
	RequiresConfiguration  bool                 `json:"requires_configuration,omitempty"`
	Requirements           TemplateRequirements `json:"requirements"`
	Manifest               *TemplateManifest    `json:"manifest,omitempty"`
	TemplateFacts
	// ManagedDatabase is set when the template can use a managed database.
	ManagedDatabase *TemplateManagedDatabase `json:"managed_database,omitempty"`
	// Access says how to get in after an install; nil when the template does not record it.
	Access *TemplateAccess `json:"access,omitempty"`
	// Mail lists the variables the app reads for mail.
	Mail *TemplateMail `json:"mail,omitempty"`
}

// TemplateAccess mirrors internal/catalog's Access. Password is only ever a default the project publishes.
type TemplateAccess struct {
	Kind        string `json:"kind"`
	Service     string `json:"service"`
	Path        string `json:"path,omitempty"`
	Username    string `json:"username,omitempty"`
	UsernameEnv string `json:"username_env,omitempty"`
	PasswordEnv string `json:"password_env,omitempty"`
	Password    string `json:"password,omitempty"` //nolint:gosec // a published default, never a secret
	File        string `json:"file,omitempty"`
	Source      string `json:"source"`
}

// TemplateMail mirrors internal/catalog's Mail.
type TemplateMail struct {
	Services []string          `json:"services"`
	Env      map[string]string `json:"env"`
	Source   string            `json:"source"`
}

// TemplateManagedDatabase is the engine and the bundled service a managed database replaces.
type TemplateManagedDatabase struct {
	Engine  string `json:"engine"`
	Version string `json:"version"`
	Service string `json:"service"`
}

// TemplateManifest carries only the manifest fields the CLI acts on.
type TemplateManifest struct {
	Tags           []string `json:"tags,omitempty"`
	ConsoleCommand []string `json:"console_command,omitempty"`
	// Capabilities lists the elevated access the template declares, one entry per class and service.
	Capabilities []TemplateCapability `json:"capabilities,omitempty"`
}

// TemplateCapability mirrors one declared capability of a template manifest.
type TemplateCapability struct {
	Class   string   `json:"class"`
	Service string   `json:"service"`
	Reason  string   `json:"reason"`
	Caps    []string `json:"caps,omitempty"`
}

// TemplateRequirements mirrors internal/catalog's Requirements.
type TemplateRequirements struct {
	Level       string               `json:"level"`
	Findings    []TemplateFinding    `json:"findings"`
	Protections []TemplateProtection `json:"protections"`
}

// TemplateFinding mirrors internal/catalog's Finding.
type TemplateFinding struct {
	Code     string   `json:"code"`
	Severity string   `json:"severity"`
	Services []string `json:"services,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Message  string   `json:"message"`
}

// TemplateProtection mirrors internal/catalog's Protection.
type TemplateProtection struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// SaveAppAsTemplateRequest mirrors internal/api's
// saveAppAsTemplateRequest: POST /api/v1/apps/{name}/save-as-template's
// body.
type SaveAppAsTemplateRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// CustomTemplateListItem mirrors internal/api's customTemplateListItem:
// one entry in GET /api/v1/templates/custom, without the full compose
// body (see CustomTemplateDetail).
type CustomTemplateListItem struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Description           string `json:"description"`
	SourceApp             string `json:"source_app,omitempty"`
	RequiresConfiguration bool   `json:"requires_configuration"`
	CreatedAt             string `json:"created_at"`
}

// CustomTemplateDetail mirrors internal/api's customTemplateDetail:
// POST /api/v1/apps/{name}/save-as-template's own response, including
// the derived compose.yaml body and which env var keys ended up
// required (never which secret values: see compose.
// FromDesiredServices' own doc comment for why there never are any).
type CustomTemplateDetail struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	SourceApp             string   `json:"source_app,omitempty"`
	Compose               string   `json:"compose"`
	RequiresConfiguration bool     `json:"requires_configuration"`
	RequiredEnvKeys       []string `json:"required_env_keys,omitempty"`
	CreatedAt             string   `json:"created_at"`
}

// SetSecretRequest mirrors internal/api's setSecretRequest
// (internal/api/secrets.go).
type SetSecretRequest struct {
	Value           string `json:"value"`
	OverwriteLocked bool   `json:"overwrite_locked"`
	BuildTime       *bool  `json:"build_time,omitempty"`
	DeclareEnv      *bool  `json:"declare_env,omitempty"`
	OnlyIfAbsent    bool   `json:"only_if_absent,omitempty"`
}

// SecretKeyResource mirrors internal/api's secretKeyResource
// (internal/api/secrets.go): a secret's key and locked state, never its
// value. UpdatedAt is RFC3339, and Stale reports whether it's older than
// the effective secret rotation warning threshold.
type SecretKeyResource struct {
	Key       string `json:"key"`
	Locked    bool   `json:"locked"`
	BuildTime bool   `json:"build_time"`
	UpdatedAt string `json:"updated_at"`
	Stale     bool   `json:"stale"`
	// ExpiresAt is the optional expiry date (RFC3339), empty when none.
	ExpiresAt string `json:"expires_at,omitempty"`
}

// SetSecretBuildTimeRequest mirrors internal/api's setSecretBuildTimeRequest.
type SetSecretBuildTimeRequest struct {
	BuildTime bool `json:"build_time"`
}

// SetSecretLockRequest mirrors internal/api's setSecretLockRequest
// (internal/api/secrets.go).
type SetSecretLockRequest struct {
	Locked bool `json:"locked"`
}

// IntegrationCatalogEnvVarResource mirrors internal/api's
// integrationCatalogEnvVar (internal/api/app_integrations.go).
type IntegrationCatalogEnvVarResource struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Default     string `json:"default,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
}

// IntegrationCatalogEntryResource mirrors internal/api's
// integrationCatalogEntry: one internal/integrations.Catalog entry, GET
// /api/v1/integrations' wire shape.
type IntegrationCatalogEntryResource struct {
	Key         string                             `json:"key"`
	Name        string                             `json:"name"`
	Description string                             `json:"description"`
	DocsURL     string                             `json:"docs_url"`
	EnvVars     []IntegrationCatalogEnvVarResource `json:"env_vars"`
	Frameworks  []string                           `json:"frameworks,omitempty"`
}

// AppIntegrationResource mirrors internal/api's appIntegrationResource:
// one app's attached integration. Field values are never included here,
// the same "names only" shape SecretKeyResource already establishes.
type AppIntegrationResource struct {
	ID             string `json:"id"`
	AppName        string `json:"app_name,omitempty"`
	IntegrationKey string `json:"integration_key"`
	Name           string `json:"name"`
	CreatedAt      string `json:"created_at,omitempty"`
	UpdatedAt      string `json:"updated_at,omitempty"`
}

// AttachAppIntegrationRequest mirrors internal/api's
// attachAppIntegrationRequest.
type AttachAppIntegrationRequest struct {
	IntegrationKey string            `json:"integration_key"`
	Fields         map[string]string `json:"fields"`
}

// SharedEnvVarResource mirrors internal/api's sharedEnvVarResource
// (internal/api/shared_env_secrets.go): one shared env var at the
// project/organization/environment tier. Value is always "" for a
// secret-marked entry, matching SecretKeyResource's own "never a value"
// rule above. UpdatedAt/Stale are only populated when Secret is true, see
// sharedEnvVarResource's own doc comment.
type SharedEnvVarResource struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Secret    bool   `json:"secret"`
	UpdatedAt string `json:"updated_at,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
}

// SetSharedEnvSecretRequest mirrors internal/api's
// setSharedEnvSecretRequest (internal/api/shared_env_secrets.go).
type SetSharedEnvSecretRequest struct {
	Value string `json:"value"`
}

// GitSourceResource mirrors internal/api's gitSourceResource
// (internal/api/git_sources.go). Services (the deploy-spec fan-out) is
// not carried here. AdditionalServices is read only by name, to wait on
// the sibling deploys.
type GitSourceResource struct {
	AdditionalServices map[string]json.RawMessage `json:"additional_services,omitempty"`
	// Services fan out from this source as <app>-<key>.
	Services map[string]json.RawMessage `json:"services,omitempty"`

	ServiceName string `json:"service_name"`
	RepoURL     string `json:"repo_url"`
	Branch      string `json:"branch"`
	BuildType   string `json:"build_type"`
	BuildPath   string `json:"build_path,omitempty"`
	// ComposePath is set only for a compose app deployed from git.
	ComposePath string `json:"compose_path,omitempty"`
	// BaseDirectory is the build context, relative to the repository root.
	BaseDirectory string `json:"base_directory,omitempty"`
	// BuildArgs and BuildSecretNames apply to every build of this source.
	BuildArgs        map[string]string `json:"build_args,omitempty"`
	BuildSecretNames []string          `json:"build_secret_names,omitempty"`
	// BuildCommand and PublishDir build a static site before serving it.
	BuildCommand string `json:"build_command,omitempty"`
	PublishDir   string `json:"publish_dir,omitempty"`
	StaticSPA    bool   `json:"static_spa"`
	// ResolvedBuild states what a deploy builds, in plain terms.
	ResolvedBuild GitSourceResolvedBuild `json:"resolved_build"`
	// TriggerMode mirrors store.GitSource.TriggerMode: "push" (default)
	// or "release", see internal/api's normalizeGitSourceTriggerMode.
	TriggerMode string `json:"trigger_mode,omitempty"`
	HasToken    bool   `json:"has_token"`
	WebhookURL  string `json:"webhook_url"`
	// WebhookURLWarning is private_address or no_public_url when WebhookURL cannot be reached by a git host.
	WebhookURLWarning string `json:"webhook_url_warning,omitempty"`
	// WebhookRegistration is the outcome of registering the webhook on the provider.
	WebhookRegistration *GitWebhookRegistrationResource `json:"webhook_registration,omitempty"`
	// Poll is the missed-webhook poller's view of the source.
	Poll          *GitPollStatusResource `json:"poll,omitempty"`
	WebhookSecret string                 `json:"webhook_secret,omitempty"`
	// WebhookSecretGraceUntil is when the previous secret stops verifying, RFC 3339, empty outside a grace window.
	WebhookSecretGraceUntil string `json:"webhook_secret_grace_until,omitempty"`
	PreviewEnabled          bool   `json:"preview_enabled"`
	// PostPRComments mirrors store.GitSource.PostPRComments: the opt-in
	// toggle for a preview deploy's GitHub PR comment/commit status, set
	// via SetPreviewPostPRComments (preview-settings, same route as
	// PreviewEnabled).
	PostPRComments bool `json:"post_pr_comments"`
	// PRCommentCommands and PRCommentCommandsForks mirror the store fields,
	// set via SetPRCommentCommands.
	PRCommentCommands      bool `json:"pr_comment_commands"`
	PRCommentCommandsForks bool `json:"pr_comment_commands_forks"`
	// DeployPaths, DeployPathsIgnore and ReportStatus mirror the store
	// fields of the same names, set via SetGitDeploySettings.
	DeployPaths       []string `json:"deploy_paths"`
	DeployPathsIgnore []string `json:"deploy_paths_ignore"`
	ReportStatus      bool     `json:"report_status"`
	WaitForCI         bool     `json:"wait_for_ci"`
	CIRequiredChecks  []string `json:"ci_required_checks"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
}

// GitDeploySettings mirrors internal/api's gitDeploySettings.
type GitDeploySettings struct {
	DeployPaths       []string `json:"deploy_paths"`
	DeployPathsIgnore []string `json:"deploy_paths_ignore"`
	ReportStatus      bool     `json:"report_status"`
	WaitForCI         bool     `json:"wait_for_ci"`
	CIRequiredChecks  []string `json:"ci_required_checks"`
	TagPattern        string   `json:"tag_pattern"`
	BranchPattern     string   `json:"branch_pattern"`
	FetchSubmodules   bool     `json:"fetch_submodules"`
	FetchLFS          bool     `json:"fetch_lfs"`
	DependencyFilter  bool     `json:"dependency_filter"`
}

// SetGitDeploySettingsRequest mirrors internal/api's
// setGitDeploySettingsRequest; a nil field keeps its current value.
type SetGitDeploySettingsRequest struct {
	DependencyFilter  *bool     `json:"dependency_filter,omitempty"`
	DeployPaths       *[]string `json:"deploy_paths,omitempty"`
	DeployPathsIgnore *[]string `json:"deploy_paths_ignore,omitempty"`
	ReportStatus      *bool     `json:"report_status,omitempty"`
	WaitForCI         *bool     `json:"wait_for_ci,omitempty"`
	CIRequiredChecks  *[]string `json:"ci_required_checks,omitempty"`
	TagPattern        *string   `json:"tag_pattern,omitempty"`
	BranchPattern     *string   `json:"branch_pattern,omitempty"`
	FetchSubmodules   *bool     `json:"fetch_submodules,omitempty"`
	FetchLFS          *bool     `json:"fetch_lfs,omitempty"`
}

// SetGitSourceRequest mirrors internal/api's setGitSourceRequest
// (internal/api/git_sources.go), minus the multi-service Services/
// AdditionalServices fields (see GitSourceResource's own doc comment).
type SetGitSourceRequest struct {
	RepoURL   string `json:"repo_url"`
	Branch    string `json:"branch,omitempty"`
	BuildType string `json:"build_type,omitempty"`
	BuildPath string `json:"build_path,omitempty"`
	// BaseDirectory is the build context, relative to the repository root.
	BaseDirectory string `json:"base_directory,omitempty"`
	BuildCommand  string `json:"build_command,omitempty"`
	PublishDir    string `json:"publish_dir,omitempty"`
	StaticSPA     bool   `json:"static_spa,omitempty"`
	Token         string `json:"token,omitempty"`
	TriggerMode   string `json:"trigger_mode,omitempty"`
}

// GitSourceResolvedBuild mirrors internal/api's gitSourceResolvedBuild.
type GitSourceResolvedBuild struct {
	ContextDir     string `json:"context_dir"`
	DockerfilePath string `json:"dockerfile_path,omitempty"`
	Summary        string `json:"summary"`
}

// SetGitSourceBuildRequest mirrors internal/api's setGitSourceBuildRequest.
type SetGitSourceBuildRequest struct {
	BuildType     string `json:"build_type"`
	BuildPath     string `json:"build_path"`
	BaseDirectory string `json:"base_directory"`
	BuildCommand  string `json:"build_command"`
	PublishDir    string `json:"publish_dir"`
	StaticSPA     *bool  `json:"static_spa,omitempty"`
}

// StaticBuildSuggestion mirrors internal/repolayout's StaticBuildSuggestion.
type StaticBuildSuggestion struct {
	PresetID   string `json:"preset_id"`
	PresetName string `json:"preset_name"`
	Command    string `json:"command"`
	PublishDir string `json:"publish_dir"`
}

// GitBuildSuggestion mirrors internal/repolayout's Suggestion.
type GitBuildSuggestion struct {
	BuildType      string `json:"build_type"`
	DockerfilePath string `json:"dockerfile_path,omitempty"`
	BaseDirectory  string `json:"base_directory,omitempty"`
	Reason         string `json:"reason"`
	ReasonCode     string `json:"reason_code"`
	Recommended    bool   `json:"recommended"`
}

// GitBuildDetection mirrors internal/api's detectGitSourceResponse.
type GitBuildDetection struct {
	Branch             string               `json:"branch"`
	LooksLikeMonorepo  bool                 `json:"looks_like_monorepo"`
	RootHasApp         bool                 `json:"root_has_app"`
	Tools              []string             `json:"tools"`
	Dockerfiles        []string             `json:"dockerfiles"`
	DockerfileStages   map[string][]string  `json:"dockerfile_stages,omitempty"`
	ComposeFiles       []string             `json:"compose_files"`
	Suggestions        []GitBuildSuggestion `json:"suggestions"`
	Truncated          bool                 `json:"truncated"`
	NeedsBuildSettings bool                 `json:"needs_build_settings"`
	Packages           []WorkspacePackage   `json:"packages"`
	// StaticBuild prefills a static build when the repository root is a known static-site framework.
	StaticBuild *StaticBuildSuggestion `json:"static_build,omitempty"`
}

// WorkspacePackage mirrors internal/repolayout's Package.
type WorkspacePackage struct {
	Name       string   `json:"name"`
	Dir        string   `json:"dir"`
	Tool       string   `json:"tool"`
	Dockerfile string   `json:"dockerfile,omitempty"`
	DependsOn  []string `json:"depends_on"`
	WatchPaths []string `json:"watch_paths"`
}

// GitSourceAffected mirrors internal/api's affectedResponse.
type GitSourceAffected struct {
	AppDeploys bool                     `json:"app_deploys"`
	Reason     string                   `json:"reason,omitempty"`
	Packages   []GitSourceAffectedEntry `json:"packages"`

	Push             BuildVerdict `json:"push"`
	Dependency       BuildVerdict `json:"dependency"`
	DependencyFilter bool         `json:"dependency_filter"`
	ChangedFiles     int          `json:"changed_files"`
}

// BuildVerdict is whether a change rebuilds an app, and why.
type BuildVerdict struct {
	Rebuild bool     `json:"rebuild"`
	Code    string   `json:"code"`
	Reason  string   `json:"reason"`
	File    string   `json:"file,omitempty"`
	Via     []string `json:"via,omitempty"`
}

// GitPushDecision is one recorded push decision.
type GitPushDecision struct {
	CommitSHA string `json:"commit_sha"`
	Ref       string `json:"ref"`
	Rebuild   bool   `json:"rebuild"`
	Code      string `json:"code"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"created_at"`
}

// GitSourceAffectedEntry is one workspace package's verdict.
type GitSourceAffectedEntry struct {
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Affected bool   `json:"affected"`
}

// AppScheduleResource mirrors internal/api's appScheduleResource
// (GET/PUT /api/v1/apps/{name}/schedule).
type AppScheduleResource struct {
	ServiceName string     `json:"service_name"`
	Cron        string     `json:"cron"`
	Branch      string     `json:"branch"`
	Timezone    string     `json:"timezone"`
	Enabled     bool       `json:"enabled"`
	NextRunAt   *time.Time `json:"next_run_at,omitempty"`
	RunAt       *time.Time `json:"run_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// SetAppScheduleRequest mirrors internal/api's setAppScheduleRequest.
// Enabled defaults to true server-side when nil.
type SetAppScheduleRequest struct {
	Cron     string `json:"cron,omitempty"`
	RunAt    string `json:"run_at,omitempty"`
	Branch   string `json:"branch"`
	Timezone string `json:"timezone,omitempty"`
	Enabled  *bool  `json:"enabled,omitempty"`
}

// ScheduledDeployRequest mirrors internal/api's createScheduledDeployRequest.
type ScheduledDeployRequest struct {
	RunAt string `json:"run_at"`
	Image string `json:"image,omitempty"`
	Ref   string `json:"ref,omitempty"`
}

// ScheduledDeploy mirrors internal/api's scheduledDeployResource.
type ScheduledDeploy struct {
	ID          string     `json:"id"`
	ServiceName string     `json:"service_name"`
	Kind        string     `json:"kind"`
	Image       string     `json:"image,omitempty"`
	Ref         string     `json:"ref,omitempty"`
	RunAt       time.Time  `json:"run_at"`
	Status      string     `json:"status"`
	Reason      string     `json:"reason,omitempty"`
	ApprovalID  string     `json:"approval_id,omitempty"`
	CreatedBy   string     `json:"created_by,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	// The fields below are set for a scheduled promotion only.
	SourceApp     string `json:"source_app,omitempty"`
	EnvironmentID string `json:"environment_id,omitempty"`
	ReleaseID     string `json:"release_id,omitempty"`
	IncludeEnv    bool   `json:"include_env,omitempty"`
	BatchID       string `json:"batch_id,omitempty"`
	// Warning is set on a save whose image its registry could not confirm.
	Warning string `json:"warning,omitempty"`
}

// AppScheduleHistoryEntry mirrors internal/api's appScheduleHistoryResource
// (GET /api/v1/apps/{name}/schedule/history).
type AppScheduleHistoryEntry struct {
	ID           string    `json:"id"`
	ScheduledFor time.Time `json:"scheduled_for"`
	FiredAt      time.Time `json:"fired_at"`
	Status       string    `json:"status"`
	Reason       string    `json:"reason,omitempty"`
}

// NotificationChannelResource mirrors internal/api's
// notificationChannelResource (internal/api/notification_channels.go).
type NotificationChannelResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	NotifyURL string `json:"notify_url"`
	Enabled   bool   `json:"enabled"`
	// NotifyDeviceLogin is true when the channel gets a link-only notice
	// while a CLI login awaits approval.
	NotifyDeviceLogin bool `json:"notify_device_login"`
	// NotifyDeviceLoginExpired is true when the channel is told a pending
	// CLI login expired unapproved.
	NotifyDeviceLoginExpired bool   `json:"notify_device_login_expired"`
	MessageTemplate          string `json:"message_template"`
	FailingStreak            int    `json:"failing_streak"`
	CreatedAt                string `json:"created_at"`
	UpdatedAt                string `json:"updated_at"`
	ProjectID                string `json:"project_id,omitempty"`
	InteractiveApprovals     bool   `json:"interactive_approvals,omitempty"`
}

// CreateNotificationChannelRequest mirrors internal/api's
// createNotificationChannelRequest.
type CreateNotificationChannelRequest struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	NotifyURL string `json:"notify_url"`
	Enabled   *bool  `json:"enabled,omitempty"`
	// NotifyDeviceLogin opts the channel into the CLI-login-waiting notice.
	NotifyDeviceLogin bool `json:"notify_device_login,omitempty"`
	// NotifyDeviceLoginExpired opts the channel into the login-expired notice.
	NotifyDeviceLoginExpired bool `json:"notify_device_login_expired,omitempty"`
	// MessageTemplate replaces the text of deploy and alert messages.
	MessageTemplate string `json:"message_template,omitempty"`
	// ProjectID limits the channel to one project; blank is instance wide.
	ProjectID string `json:"project_id,omitempty"`
	// InteractiveApprovals keeps the Slack and Discord opt-in; a blank secret keeps the stored one.
	InteractiveApprovals bool `json:"interactive_approvals,omitempty"`
}

// TestNotificationChannelRequest mirrors internal/api's
// testNotificationChannelRequest.
type TestNotificationChannelRequest struct {
	Kind      string `json:"kind"`
	NotifyURL string `json:"notify_url"`
}

// UpdateNotificationChannelRequest is the same shape as
// CreateNotificationChannelRequest: handleUpdateNotificationChannel
// reuses createNotificationChannelRequest.toChannel for both, the same
// "one request type for create and update" shape ScheduledTaskRequest
// and FeatureFlagRequest already use for their own resources.
type UpdateNotificationChannelRequest = CreateNotificationChannelRequest

// NotificationDeliveryResource mirrors internal/api's
// notificationDeliveryResource (internal/api/notification_channels.go).
type NotificationDeliveryResource struct {
	ID        string `json:"id"`
	ChannelID string `json:"channel_id"`
	Trigger   string `json:"trigger"`
	Success   bool   `json:"success"`
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"created_at"`
	// RetryOf is the first failed delivery this row sends again.
	RetryOf string `json:"retry_of,omitempty"`
}

// PushSubscriptionResource mirrors internal/api's
// pushSubscriptionResource (internal/api/push_subscriptions.go): one
// browser registered for the "webpush" notification-channel kind.
type PushSubscriptionResource struct {
	ID        string `json:"id"`
	UserAgent string `json:"user_agent"`
	CreatedAt string `json:"created_at"`
}

// ScheduledTaskResource mirrors internal/api's scheduledTaskResource
// (internal/api/scheduled_tasks.go). Command is a real argv (no shell),
// and LastRun* describe only the single most recent run in place: there
// is no separate run-history endpoint.
type ScheduledTaskResource struct {
	ID          string   `json:"id,omitempty"`
	ServiceName string   `json:"service_name,omitempty"`
	Command     []string `json:"command"`
	Schedule    string   `json:"schedule"`
	Enabled     bool     `json:"enabled"`
	// ConcurrencyPolicy is one of "allow", "forbid", "replace": what
	// happens when this task's next due run finds a previous invocation
	// of itself still executing. Empty on a request defaults to "allow"
	// server-side.
	ConcurrencyPolicy string `json:"concurrency_policy"`
	// OverlapPolicy is allow, skip or queue-one; empty for replace and queue.
	OverlapPolicy  string `json:"overlap_policy,omitempty"`
	AlertOnFailure bool   `json:"alert_on_failure"`
	KeepRuns       int    `json:"keep_runs"`
	KeepDays       int    `json:"keep_days"`

	LastRunAt     *time.Time `json:"last_run_at,omitempty"`
	LastRunStatus string     `json:"last_run_status,omitempty"`
	LastRunOutput string     `json:"last_run_output,omitempty"`
	// LastRunOutputWithheld means the last run printed output this token may not read.
	LastRunOutputWithheld bool `json:"last_run_output_withheld,omitempty"`
	// CommandWithheld means this token may not read the command.
	CommandWithheld bool `json:"command_withheld,omitempty"`
	// ConsecutiveFailures mirrors internal/api's own field: what a
	// kind=scheduled_task_failure alert rule watches.
	ConsecutiveFailures int `json:"consecutive_failures"`

	// Scheduled job fields (internal/api/scheduled_tasks.go): Name, Mode
	// (fresh or exec), Timezone, retry/timeout/catch-up policy, limits,
	// and live scheduling state.
	Name                   string     `json:"name,omitempty"`
	Mode                   string     `json:"mode,omitempty"`
	Timezone               string     `json:"timezone,omitempty"`
	TimeoutSeconds         int        `json:"timeout_seconds,omitempty"`
	MaxRetries             int        `json:"max_retries,omitempty"`
	RetryBackoffSeconds    int        `json:"retry_backoff_seconds,omitempty"`
	CatchUp                string     `json:"catch_up,omitempty"`
	CatchUpLookbackSeconds int        `json:"catch_up_lookback_seconds,omitempty"`
	CPULimitMillis         int        `json:"cpu_limit_millis,omitempty"`
	MemoryLimitMB          int        `json:"memory_limit_mb,omitempty"`
	WarnAfterSeconds       int        `json:"warn_after_seconds,omitempty"`
	Source                 string     `json:"source,omitempty"`
	ConsecutiveMissed      int        `json:"consecutive_missed"`
	RunningSince           *time.Time `json:"running_since,omitempty"`
	NextRunAt              *time.Time `json:"next_run_at,omitempty"`
	HeartbeatHost          string     `json:"heartbeat_host,omitempty"`
	HeartbeatConfigured    bool       `json:"heartbeat_configured,omitempty"`
	// AfterJob is the job this one runs after, instead of on Schedule.
	AfterJob     string `json:"after_job,omitempty"`
	AfterJobName string `json:"after_job_name,omitempty"`
	// RunID is set on the response to a run-now call.
	RunID string `json:"run_id,omitempty"`
	// HTTP is the request an http-mode job sends instead of a command.
	HTTP *JobHTTP `json:"http,omitempty"`

	CreatedAt time.Time `json:"created_at,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// JobRunResource mirrors internal/api's scheduledTaskRunResource: one job
// run. Output is only populated when a single run is fetched.
type JobRunResource struct {
	ID           string     `json:"id"`
	TaskID       string     `json:"task_id"`
	JobName      string     `json:"job_name,omitempty"`
	ServiceName  string     `json:"service_name"`
	Trigger      string     `json:"trigger"`
	Status       string     `json:"status"`
	ScheduledFor *time.Time `json:"scheduled_for,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	ExitCode     *int       `json:"exit_code,omitempty"`
	DurationMS   int64      `json:"duration_ms"`
	Attempts     int        `json:"attempts"`
	NodeID       string     `json:"node_id,omitempty"`
	Mode         string     `json:"mode,omitempty"`
	Message      string     `json:"message,omitempty"`
	Output       string     `json:"output,omitempty"`
	// OneOffJobID is set on runs of a one-off job.
	OneOffJobID string `json:"one_off_job_id,omitempty"`
	// DriverLogPath is the full spark-submit driver log on the app volume.
	DriverLogPath string `json:"driver_log_path,omitempty"`
	// OutputWithheld means the run printed output this token may not read (it lacks read_sensitive).
	OutputWithheld bool `json:"output_withheld,omitempty"`
}

// ScheduledTaskRequest mirrors the fields internal/api's
// scheduledTaskResource actually reads from a create/update request
// body (Command, Schedule, Enabled); ID and ServiceName always come
// from the URL, never the body.
type ScheduledTaskRequest struct {
	Command  []string `json:"command"`
	Schedule string   `json:"schedule"`
	Enabled  bool     `json:"enabled"`
	// ConcurrencyPolicy is one of "allow", "forbid", "replace", "queue",
	// or empty (server-side default "allow").
	ConcurrencyPolicy string `json:"concurrency_policy,omitempty"`

	// Scheduled job fields; zero values are omitted so an update leaves
	// the stored value alone.
	Name                   string `json:"name,omitempty"`
	Mode                   string `json:"mode,omitempty"`
	Timezone               string `json:"timezone,omitempty"`
	TimeoutSeconds         int    `json:"timeout_seconds,omitempty"`
	MaxRetries             int    `json:"max_retries,omitempty"`
	RetryBackoffSeconds    int    `json:"retry_backoff_seconds,omitempty"`
	CatchUp                string `json:"catch_up,omitempty"`
	CatchUpLookbackSeconds int    `json:"catch_up_lookback_seconds,omitempty"`
	CPULimitMillis         int    `json:"cpu_limit_millis,omitempty"`
	MemoryLimitMB          int    `json:"memory_limit_mb,omitempty"`
	WarnAfterSeconds       int    `json:"warn_after_seconds,omitempty"`
	// HeartbeatURL and HeartbeatFailURL are sent only; the server never returns them.
	HeartbeatURL     string `json:"heartbeat_url,omitempty"`
	HeartbeatFailURL string `json:"heartbeat_fail_url,omitempty"`
	HeartbeatClear   bool   `json:"heartbeat_clear,omitempty"`
	// HTTP makes the job call a path on the app (Mode "http").
	HTTP *JobHTTP `json:"http,omitempty"`
	// Guard rails are pointers so an update leaves unset ones alone.
	AlertOnFailure *bool `json:"alert_on_failure,omitempty"`
	KeepRuns       *int  `json:"keep_runs,omitempty"`
	KeepDays       *int  `json:"keep_days,omitempty"`
	// Spark builds the command, memory cap and timeout for a spark-submit job.
	Spark *JobSpark `json:"spark,omitempty"`
	// AfterJob chains the job after another one (ID or name); nil leaves it, "" unchains.
	AfterJob *string `json:"after_job,omitempty"`
}

// JobSpark mirrors the spark-submit job preset body.
type JobSpark struct {
	Application string   `json:"application"`
	Args        []string `json:"args,omitempty"`
	Master      string   `json:"master,omitempty"`
	LogDir      string   `json:"log_dir,omitempty"`
}

// JobHTTP mirrors internal/api's jobHTTPResource. Background jobs are
// awaited by the control plane under APP_JOBS_BACKGROUND_TIMEOUT.
type JobHTTP struct {
	Method     string `json:"method,omitempty"`
	Path       string `json:"path"`
	Body       string `json:"body,omitempty"`
	Background bool   `json:"background,omitempty"`
	// Headers hold names and secret references only, never secret values.
	Headers []JobHeader `json:"headers,omitempty"`
	// BodyWithheld is set when the caller may not read the body.
	BodyWithheld bool `json:"body_withheld,omitempty"`
}

// JobHeader is one http job request header: a literal Value or a SecretRef
// naming an app env var, with Prefix (such as "Bearer ") before the secret.
type JobHeader struct {
	Name      string `json:"name"`
	Value     string `json:"value,omitempty"`
	SecretRef string `json:"secretRef,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
}

// FeatureFlagResource mirrors internal/api's featureFlagResource
// (internal/api/feature_flags.go). Key is globally unique across the
// whole platform, not just within ServiceName: see that file's own
// migration comment for why.
type FeatureFlagResource struct {
	ID                string    `json:"id,omitempty"`
	Key               string    `json:"key"`
	Name              string    `json:"name"`
	Description       string    `json:"description,omitempty"`
	ServiceName       string    `json:"service_name,omitempty"`
	Enabled           bool      `json:"enabled"`
	RolloutPercentage int       `json:"rollout_percentage"`
	CreatedAt         time.Time `json:"created_at,omitempty"`
	UpdatedAt         time.Time `json:"updated_at,omitempty"`
	// Environments overrides Enabled per environment name.
	Environments map[string]bool   `json:"environments,omitempty"`
	Rules        []FeatureFlagRule `json:"rules,omitempty"`
}

// FeatureFlagRule mirrors one attribute rule of a feature flag.
type FeatureFlagRule struct {
	Attribute string   `json:"attribute"`
	Operator  string   `json:"operator"`
	Values    []string `json:"values"`
}

// FeatureFlagRequest mirrors the fields internal/api's featureFlagResource
// actually reads from a create/update request body. Key is only read on
// create; an update ignores it (ID and ServiceName always come from the
// URL, same as ScheduledTaskRequest above).
type FeatureFlagRequest struct {
	Key               string `json:"key,omitempty"`
	Name              string `json:"name"`
	Description       string `json:"description,omitempty"`
	Enabled           bool   `json:"enabled"`
	RolloutPercentage int    `json:"rollout_percentage"`
	// Nil keeps the saved value on update; a pointer to an empty one clears it.
	Environments *map[string]bool   `json:"environments,omitempty"`
	Rules        *[]FeatureFlagRule `json:"rules,omitempty"`
}

// EvaluateFlagResource mirrors internal/api's evaluateFlagResource: the
// tiny shape GET /api/v1/flags/evaluate/{key} returns.
type EvaluateFlagResource struct {
	Key     string `json:"key"`
	Enabled bool   `json:"enabled"`
}

// CreateAlertRuleRequest mirrors the fields internal/api's ruleResource
// actually reads from a create request body; id always comes from the
// server. resource_id defaults to the app in the URL. A
// kind=cert_expiry rule needs none of the threshold or crashloop fields
// below: it watches every stored certificate platform-wide, not this
// rule's own resource_id.
type CreateAlertRuleRequest struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Metric     string `json:"metric,omitempty"`
	Comparator string `json:"comparator,omitempty"`
	// ResourceID is "database:<name>" for a threshold rule on a linked database, or "domain:<host>".
	ResourceID            string  `json:"resource_id,omitempty"`
	Threshold             float64 `json:"threshold,omitempty"`
	ForDuration           string  `json:"for_duration,omitempty"`
	RestartCountThreshold int     `json:"restart_count_threshold,omitempty"`
	RestartWindow         string  `json:"restart_window,omitempty"`
	// ScheduledTaskID is kind=scheduled_task_failure-only: which of this
	// app's scheduled tasks the rule watches. RestartCountThreshold above
	// doubles as its consecutive-failure threshold.
	ScheduledTaskID string `json:"scheduled_task_id,omitempty"`
	// BackupResourceKind/BackupDatabaseName/BackupServiceName/
	// BackupVolumeName are kind=backup_missing-only: which database or
	// service volume the rule watches. ForDuration above doubles as its
	// overdue grace period.
	BackupResourceKind string `json:"backup_resource_kind,omitempty"`
	BackupDatabaseName string `json:"backup_database_name,omitempty"`
	BackupServiceName  string `json:"backup_service_name,omitempty"`
	BackupVolumeName   string `json:"backup_volume_name,omitempty"`
	// SLO is kind=slo_burn-only: the request-based SLO the rule watches.
	SLO *AlertSLOConfig `json:"slo,omitempty"`
	// LogRule is kind=log_pattern and log_level_rate only.
	LogRule    *AlertLogRule `json:"log_rule,omitempty"`
	ChannelID  string        `json:"channel_id,omitempty"`
	NotifyURL  string        `json:"notify_url,omitempty"`
	NotifyKind string        `json:"notify_kind,omitempty"`
	Enabled    bool          `json:"enabled"`

	Severity            string            `json:"severity,omitempty"`
	Labels              map[string]string `json:"labels,omitempty"`
	ConsecutiveFailures int               `json:"consecutive_failures,omitempty"`
	FlapThreshold       int               `json:"flap_threshold,omitempty"`
	FlapWindow          string            `json:"flap_window,omitempty"`
	EscalateChannelID   string            `json:"escalate_channel_id,omitempty"`
	EscalateAfter       string            `json:"escalate_after,omitempty"`
	Runbook             string            `json:"runbook,omitempty"`
	Action              string            `json:"action,omitempty"`
}

// UpdateAlertRuleRequest is the same shape as CreateAlertRuleRequest:
// handleUpdateAlertRule reuses ruleResource.toRule for both, the same
// "one request type for create and update" shape ScheduledTaskRequest
// and FeatureFlagRequest already use for their own resources.
type UpdateAlertRuleRequest = CreateAlertRuleRequest

// BackupTargetResource mirrors internal/api's backupTargetResource
// (internal/api/backup_targets.go). No credential fields: access_key_id
// and secret_access_key are write-only, accepted through
// CreateBackupTargetRequest/UpdateBackupTargetRequest and never echoed
// back in any response.
type BackupTargetResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket"`
	CreatedAt string `json:"created_at"`
	// EncryptDumps is true when new database dumps are age-sealed.
	EncryptDumps bool `json:"encrypt_dumps"`
	// IncrementalVolumes is true when new volume backups are encrypted and deduplicated with restic.
	IncrementalVolumes bool `json:"incremental_volumes"`
	// LocalRoot is the control plane APP_BACKUP_LOCAL_ROOT, set for local targets only.
	LocalRoot string `json:"local_root,omitempty"`
	// HostKey is the pinned SSH host key of an sftp target.
	HostKey string `json:"host_key,omitempty"`
	ShareID string `json:"share_id,omitempty"`
}

// BackupTargetEncryptionResource mirrors internal/api's backupTargetEncryptionResource.
type BackupTargetEncryptionResource struct {
	TargetID        string `json:"target_id"`
	Enabled         bool   `json:"enabled"`
	KeyAvailable    bool   `json:"key_available"`
	Recipient       string `json:"recipient,omitempty"`
	KeyStoredOffBox bool   `json:"key_stored_off_box"`
}

// CreateBackupTargetRequest mirrors internal/api's
// createBackupTargetRequest: AccessKeyID/SecretAccessKey are required
// here, unlike UpdateBackupTargetRequest where they're optional.
type CreateBackupTargetRequest struct {
	Name               string `json:"name"`
	Provider           string `json:"provider"`
	Endpoint           string `json:"endpoint,omitempty"`
	Region             string `json:"region,omitempty"`
	Bucket             string `json:"bucket"`
	AccessKeyID        string `json:"access_key_id"`
	SecretAccessKey    string `json:"secret_access_key"`
	EncryptDumps       *bool  `json:"encrypt_dumps,omitempty"`
	IncrementalVolumes bool   `json:"incremental_volumes,omitempty"`
	CABundle           string `json:"ca_bundle,omitempty"`
	// Write-only sftp key credentials and the pinned server key.
	PrivateKey           string `json:"private_key,omitempty"`
	PrivateKeyPassphrase string `json:"private_key_passphrase,omitempty"`
	HostKey              string `json:"host_key,omitempty"`
	ShareID              string `json:"share_id,omitempty"`
}

// UpdateBackupTargetRequest mirrors internal/api's
// updateBackupTargetRequest. Blank AccessKeyID/SecretAccessKey keep the
// target's existing stored credentials; set together, they rotate them.
type UpdateBackupTargetRequest struct {
	Name            string `json:"name"`
	Provider        string `json:"provider"`
	Endpoint        string `json:"endpoint,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	CABundle        string `json:"ca_bundle,omitempty"`
	ClearCABundle   bool   `json:"clear_ca_bundle,omitempty"`
	// Write-only sftp key credentials and the pinned server key.
	PrivateKey           string `json:"private_key,omitempty"`
	PrivateKeyPassphrase string `json:"private_key_passphrase,omitempty"`
	HostKey              string `json:"host_key,omitempty"`
	ShareID              string `json:"share_id,omitempty"`
}

// SFTPHostKeyScan mirrors internal/api's sftpHostKeyResponse.
type SFTPHostKeyScan struct {
	HostKey     string `json:"host_key"`
	KeyType     string `json:"key_type"`
	Fingerprint string `json:"fingerprint"`
}

// RegistryCredentialResource mirrors internal/api's
// registryCredentialResource (internal/api/registry_credentials.go). No
// password field, the same write-only convention BackupTargetResource
// uses for its own credentials. ExpiresAt/ExpiryStatus are operator-set
// metadata, not something the platform infers from the credential
// itself; ExpiryStatus is "healthy"/"expiring_soon"/"expired", empty
// when no expiry was set.
type RegistryCredentialResource struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	RegistryHost string     `json:"registry_host"`
	Username     string     `json:"username"`
	CreatedAt    string     `json:"created_at"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	ExpiryStatus string     `json:"expiry_status,omitempty"`

	Preset           string     `json:"preset,omitempty"`
	Region           string     `json:"region,omitempty"`
	LastRefreshedAt  *time.Time `json:"last_refreshed_at,omitempty"`
	NextRefreshAt    *time.Time `json:"next_refresh_at,omitempty"`
	LastRefreshError string     `json:"last_refresh_error,omitempty"`
}

// FirewallRuleResource mirrors internal/api's firewallRuleResource.
type FirewallRuleResource struct {
	ID         string `json:"id"`
	NodeID     string `json:"node_id"`
	Port       int    `json:"port"`
	Protocol   string `json:"protocol"`
	SourceCIDR string `json:"source_cidr,omitempty"`
	Action     string `json:"action"`
	Label      string `json:"label,omitempty"`
	CreatedAt  string `json:"created_at"`
}

// HostFirewallPort mirrors internal/api's hostFirewallPort.
type HostFirewallPort struct {
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

// HostFirewallResource mirrors internal/api's hostFirewallResource.
type HostFirewallResource struct {
	Installed       bool                      `json:"installed"`
	Active          bool                      `json:"active"`
	DefaultIncoming string                    `json:"default_incoming,omitempty"`
	Required        []HostFirewallPort        `json:"required"`
	Commands        []string                  `json:"commands"`
	OpenCommands    []HostFirewallOpenCommand `json:"open_commands"`
}

// HostFirewallOpenCommand mirrors internal/hostfw's OpenCommand.
type HostFirewallOpenCommand struct {
	Port    int    `json:"port"`
	Backend string `json:"backend"`
	Command string `json:"command"`
	Note    string `json:"note,omitempty"`
}

// HostFirewallActionRequest mirrors internal/api's hostFirewallActionRequest.
type HostFirewallActionRequest struct {
	DryRun bool `json:"dry_run"`
}

// CreateFirewallRuleRequest mirrors internal/api's
// createFirewallRuleRequest.
type CreateFirewallRuleRequest struct {
	Port       int    `json:"port"`
	Protocol   string `json:"protocol,omitempty"`
	SourceCIDR string `json:"source_cidr,omitempty"`
	Action     string `json:"action,omitempty"`
	Label      string `json:"label,omitempty"`
}

// AppStreamResource mirrors internal/api's appStreamResource.
type AppStreamResource struct {
	ID            string `json:"id"`
	App           string `json:"app"`
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol"`
	CreatedAt     string `json:"created_at"`
}

// CreateAppStreamRequest mirrors internal/api's createAppStreamRequest.
type CreateAppStreamRequest struct {
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol,omitempty"`
}

// CreateRegistryCredentialRequest mirrors internal/api's
// createRegistryCredentialRequest: Password is required here, unlike
// UpdateRegistryCredentialRequest where it's optional.
type CreateRegistryCredentialRequest struct {
	Name         string     `json:"name"`
	RegistryHost string     `json:"registry_host"`
	Username     string     `json:"username"`
	Password     string     `json:"password,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	// Preset (ecr, artifact_registry, acr) and Region mint a self-refreshing
	// login from the connected cloud account instead of a typed password.
	Preset string `json:"preset,omitempty"`
	Region string `json:"region,omitempty"`
}

// UpdateRegistryCredentialRequest mirrors internal/api's
// updateRegistryCredentialRequest. A blank Password keeps the
// credential's existing stored password; a non-blank one rotates it.
type UpdateRegistryCredentialRequest struct {
	Name         string     `json:"name"`
	RegistryHost string     `json:"registry_host"`
	Username     string     `json:"username"`
	Password     string     `json:"password,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
}

// NetworkDiscoverHost mirrors internal/api's nasDiscoverHost.
type NetworkDiscoverHost struct {
	IP       string   `json:"ip"`
	Name     string   `json:"name,omitempty"`
	Vendor   string   `json:"vendor,omitempty"`
	Services []string `json:"services"`
}

// NetworkDiscoverResource mirrors internal/api's nasDiscoverResource.
type NetworkDiscoverResource struct {
	Subnets       []string              `json:"subnets"`
	LimitedReason string                `json:"limited_reason,omitempty"`
	Message       string                `json:"message,omitempty"`
	Hosts         []NetworkDiscoverHost `json:"hosts"`
	Truncated     bool                  `json:"truncated,omitempty"`
	Incomplete    bool                  `json:"incomplete,omitempty"`
}

// NetworkShareResource mirrors internal/api's networkShareResource.
// Deliberately no password field: never echoed back by the API.
type NetworkShareResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	RemotePath   string `json:"remote_path"`
	MountOptions string `json:"mount_options,omitempty"`
	Username     string `json:"username,omitempty"`
	CreatedAt    string `json:"created_at"`
}

// CreateNetworkShareRequest mirrors internal/api's
// createNetworkShareRequest. Password is required for a cifs share,
// ignored for nfs.
type CreateNetworkShareRequest struct {
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	RemotePath   string `json:"remote_path"`
	MountOptions string `json:"mount_options,omitempty"`
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
}

// UpdateNetworkShareRequest mirrors internal/api's
// updateNetworkShareRequest. A blank Password keeps the share's
// existing stored password; a non-blank one rotates it.
type UpdateNetworkShareRequest struct {
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	RemotePath   string `json:"remote_path"`
	MountOptions string `json:"mount_options,omitempty"`
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
}

// NetworkTopologyNodeResource mirrors internal/api's
// networkTopologyNodeResource.
type NetworkTopologyNodeResource struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Region      string `json:"region,omitempty"`
	Status      string `json:"status"`
	Schedulable bool   `json:"schedulable"`
	MeshAddress string `json:"mesh_address,omitempty"`
	IsLocal     bool   `json:"is_local"`
}

// NetworkTopologyAppResource mirrors internal/api's
// networkTopologyAppResource.
type NetworkTopologyAppResource struct {
	Name        string   `json:"name"`
	NodeID      string   `json:"node_id"`
	Domains     []string `json:"domains,omitempty"`
	DNSName     string   `json:"dns_name,omitempty"`
	MeshAddress string   `json:"mesh_address,omitempty"`
}

// NetworkTopologyDatabaseResource mirrors internal/api's
// networkTopologyDatabaseResource.
type NetworkTopologyDatabaseResource struct {
	Name        string `json:"name"`
	Engine      string `json:"engine"`
	NodeID      string `json:"node_id"`
	DNSName     string `json:"dns_name,omitempty"`
	MeshAddress string `json:"mesh_address,omitempty"`
}

// NetworkTopologyLoadBalancerResource mirrors internal/api's
// networkTopologyLoadBalancerResource.
type NetworkTopologyLoadBalancerResource struct {
	Service   string `json:"service"`
	Algorithm string `json:"algorithm"`
}

// NetworkTopologyConnectionResource mirrors internal/api's
// networkTopologyConnectionResource.
type NetworkTopologyConnectionResource struct {
	App      string `json:"app"`
	Database string `json:"database"`
	EnvVar   string `json:"env_var,omitempty"`
}

// NetworkTopologyResource mirrors internal/api's networkTopologyResponse,
// GET /api/v1/network/topology's response body.
type NetworkTopologyResource struct {
	Zone          string                                `json:"zone"`
	MeshEnabled   bool                                  `json:"mesh_enabled"`
	Nodes         []NetworkTopologyNodeResource         `json:"nodes"`
	Apps          []NetworkTopologyAppResource          `json:"apps"`
	Databases     []NetworkTopologyDatabaseResource     `json:"databases"`
	LoadBalancers []NetworkTopologyLoadBalancerResource `json:"load_balancers"`
	Connections   []NetworkTopologyConnectionResource   `json:"connections"`
}

// NetworkProxyDomainResource mirrors internal/api's
// networkProxyDomainResource: one domain's reachability and TLS status
// row on the Traffic dashboard page.
type NetworkProxyDomainResource struct {
	Domain      string `json:"domain"`
	App         string `json:"app"`
	NodeID      string `json:"node_id"`
	NodeName    string `json:"node_name,omitempty"`
	IsLocalNode bool   `json:"is_local_node"`
	Port        int    `json:"port"`
	Reachable   bool   `json:"reachable"`
	Reason      string `json:"reason,omitempty"`
	FixCommand  string `json:"fix_command,omitempty"`
	TLSStatus   string `json:"tls_status,omitempty"`
	TLSIssuer   string `json:"tls_issuer,omitempty"`
	TLSSource   string `json:"tls_source,omitempty"`
}

// NetworkProxyResource mirrors internal/api's networkProxyResponse,
// GET /api/v1/network/proxy's response body.
type NetworkProxyResource struct {
	Domains []NetworkProxyDomainResource `json:"domains"`
}

// ProjectTopologyNodeResource mirrors internal/api's topologyNode.
type ProjectTopologyNodeResource struct {
	ID     string                     `json:"id"`
	Kind   string                     `json:"kind"`
	Label  string                     `json:"label"`
	Status *ProjectTopologyNodeStatus `json:"status,omitempty"`
}

// ProjectTopologyNodeStatus mirrors internal/api's appStatusSummary.
type ProjectTopologyNodeStatus struct {
	Label   string `json:"label"`
	Variant string `json:"variant"`
}

// ProjectTopologyEdgeResource mirrors internal/api's topologyEdge.
type ProjectTopologyEdgeResource struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// ProjectTopologyResource mirrors internal/api's topologyGraph,
// GET /api/v1/projects/{id}/topology's response body.
type ProjectTopologyResource struct {
	Nodes []ProjectTopologyNodeResource `json:"nodes"`
	Edges []ProjectTopologyEdgeResource `json:"edges"`
}

// OrganizationResource mirrors internal/api's organizationResource
// (internal/api/organizations.go).
type OrganizationResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	CreatedAt    string `json:"created_at"`
	Description  string `json:"description,omitempty"`
	Banner       string `json:"banner,omitempty"`
	Accent       string `json:"accent,omitempty"`
	ProjectCount int    `json:"project_count"`
	AppCount     int    `json:"app_count"`
	MemberCount  int    `json:"member_count"`
	IsDefault    bool   `json:"is_default"`
}

// CreateOrganizationRequest mirrors internal/api's
// createOrganizationRequest.
type CreateOrganizationRequest struct {
	Name   string `json:"name"`
	Banner string `json:"banner,omitempty"`
	Accent string `json:"accent,omitempty"`
}

// ProjectResource mirrors internal/api's projectResource
// (internal/api/projects.go). OrgID is empty when the project isn't
// filed under any organization.
type ProjectResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	OrgID     string `json:"org_id,omitempty"`
	// DefaultEnvironmentID is the environment a create in this project joins when it names none.
	DefaultEnvironmentID string `json:"default_environment_id,omitempty"`
}

// BackfillDefaultEnvironmentsResult mirrors internal/api's backfillDefaultEnvResponse.
type BackfillDefaultEnvironmentsResult struct {
	DryRun   bool                              `json:"dry_run"`
	Name     string                            `json:"environment_name"`
	Projects []BackfillDefaultEnvironmentEntry `json:"projects"`
	Applied  int                               `json:"applied"`
}

// BackfillDefaultEnvironmentEntry is one project a backfill creates or promotes a default for.
type BackfillDefaultEnvironmentEntry struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Action    string `json:"action"`
}

// SetProjectOrganizationRequest mirrors internal/api's
// setProjectOrganizationRequest. An empty OrgID clears the assignment.
type SetProjectOrganizationRequest struct {
	OrgID string `json:"org_id"`
}

// ProjectLifecycleResult mirrors internal/api's projectLifecycleResult:
// the response for StopProject/StartProject, which apps and databases in
// the project succeeded or failed the requested state change.
type ProjectLifecycleResult struct {
	SucceededApps      []string `json:"succeeded_apps"`
	SucceededDatabases []string `json:"succeeded_databases"`
	FailedApps         []string `json:"failed_apps,omitempty"`
	FailedDatabases    []string `json:"failed_databases,omitempty"`
	// ReleasedApps lists started apps whose saved changes went live without approval.
	ReleasedApps []string `json:"released_apps,omitempty"`
	// SkippedApps lists apps a stop left running or a start left stopped, with why.
	SkippedApps []ProjectSkippedApp `json:"skipped_apps,omitempty"`
	// SkippedDatabases lists databases a stop left up for apps still running.
	SkippedDatabases []ProjectSkippedApp `json:"skipped_databases,omitempty"`
}

// CreateProjectRequest mirrors internal/api's createProjectRequest.
type CreateProjectRequest struct {
	Name string `json:"name"`
}

// ProjectRestartResponse mirrors internal/api's projectRestartResponse
// (internal/api/project_restart.go): which apps a bulk restart succeeded,
// failed or was skipped on.
type ProjectRestartResponse struct {
	RestartedCount int                 `json:"restarted_count"`
	Apps           []string            `json:"apps"`
	Failed         []string            `json:"failed,omitempty"`
	Skipped        []ProjectSkippedApp `json:"skipped,omitempty"`
}

// ProjectSkippedApp is an app a project restart left alone, and why.
type ProjectSkippedApp struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// SetAppProjectRequest mirrors internal/api's setAppProjectRequest. An
// empty ProjectID clears the assignment.
type SetAppProjectRequest struct {
	ProjectID string `json:"project_id"`
}

// SetDatabaseProjectRequest mirrors internal/api's
// setDatabaseProjectRequest. An empty ProjectID clears the assignment.
type SetDatabaseProjectRequest struct {
	ProjectID string `json:"project_id"`
}

// EnvironmentResource mirrors internal/api's environmentResource
// (internal/api/environments.go).
type EnvironmentResource struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	CreatedAt string `json:"created_at"`
	Kind      string `json:"kind,omitempty"`
	Scope     string `json:"scope,omitempty"`
	SortOrder int    `json:"sort_order,omitempty"`
	// RequiredApprovers is set on PATCH responses; 0 when not reported.
	RequiredApprovers int `json:"required_approvers,omitempty"`
}

// CreateEnvironmentRequest mirrors internal/api's
// createEnvironmentRequest.
type CreateEnvironmentRequest struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected,omitempty"`
}

// UpdateEnvironmentRequest mirrors internal/api's
// updateEnvironmentRequest (PATCH /api/v1/environments/{id}).
type UpdateEnvironmentRequest struct {
	Protected bool `json:"protected"`
}

// EnvironmentCloneAppPreview mirrors internal/api's
// environmentCloneAppPreview (internal/api/environment_clone.go): one
// source app's own view inside GET .../clone/preview.
type EnvironmentCloneAppPreview struct {
	SourceApp             string   `json:"source_app"`
	SuggestedNewName      string   `json:"suggested_new_name"`
	Image                 string   `json:"image"`
	EnvVarCount           int      `json:"env_var_count"`
	SecretEnvKeys         []string `json:"secret_env_keys"`
	CurrentDomains        []string `json:"current_domains"`
	VolumeCount           int      `json:"volume_count"`
	BindMountCount        int      `json:"bind_mount_count"`
	HasHealthCheck        bool     `json:"has_health_check"`
	HasDatabaseAttachment bool     `json:"has_database_attachment"`
	HasHostPortPin        bool     `json:"has_host_port_pin"`
	ScheduledTaskCount    int      `json:"scheduled_task_count"`
}

// EnvironmentClonePreviewResource mirrors internal/api's
// environmentClonePreviewResource, GET .../clone/preview's response.
type EnvironmentClonePreviewResource struct {
	SourceEnvironment        EnvironmentResource          `json:"source_environment"`
	NewEnvironmentName       string                       `json:"new_environment_name"`
	Apps                     []EnvironmentCloneAppPreview `json:"apps"`
	EnvironmentEnvVarKeys    []string                     `json:"environment_env_var_keys"`
	EnvironmentSecretEnvKeys []string                     `json:"environment_secret_env_keys"`
	UnclonedFields           []string                     `json:"uncloned_fields"`
	Note                     string                       `json:"note"`
}

// EnvironmentCloneAppInput mirrors internal/api's
// environmentCloneAppInput: an optional per-app override inside a clone
// request. Omitted entirely for a source app means "use the
// auto-suggested name, assign no domains".
type EnvironmentCloneAppInput struct {
	SourceApp string   `json:"source_app"`
	NewName   string   `json:"new_name,omitempty"`
	Domains   []string `json:"domains,omitempty"`
}

// EnvironmentCloneRequest mirrors internal/api's environmentCloneRequest,
// POST /api/v1/environments/{id}/clone's body.
type EnvironmentCloneRequest struct {
	NewEnvironmentName string                     `json:"new_environment_name"`
	CopySecretValues   bool                       `json:"copy_secret_values,omitempty"`
	Apps               []EnvironmentCloneAppInput `json:"apps,omitempty"`
	CopyDomains        bool                       `json:"copy_domains,omitempty"`
	DomainRewrite      *DomainRewrite             `json:"domain_rewrite,omitempty"`
	ArmScheduledTasks  bool                       `json:"arm_scheduled_tasks,omitempty"`
}

// DomainRewrite mirrors store.DomainRewrite: Prefix is prepended to every
// copied hostname, or Find (a hostname or parent domain) is swapped for
// Replace.
type DomainRewrite struct {
	Prefix  string `json:"prefix,omitempty"`
	Find    string `json:"find,omitempty"`
	Replace string `json:"replace,omitempty"`
}

// EnvironmentCloneAppResult mirrors internal/api's
// environmentCloneAppResult: one cloned app's own entry inside POST
// .../clone's response.
type EnvironmentCloneAppResult struct {
	SourceApp string `json:"source_app"`
	NewApp    string `json:"new_app"`
	Image     string `json:"image"`
}

// EnvironmentCloneResultResource mirrors internal/api's
// environmentCloneResultResource, POST .../clone's response.
type EnvironmentCloneResultResource struct {
	Environment        EnvironmentResource         `json:"environment"`
	Apps               []EnvironmentCloneAppResult `json:"apps"`
	CopiedSecretValues bool                        `json:"copied_secret_values"`
	Note               string                      `json:"note"`
}

// SetAppEnvironmentRequest mirrors internal/api's
// setAppEnvironmentRequest. An empty EnvironmentID clears the
// assignment.
type SetAppEnvironmentRequest struct {
	EnvironmentID string `json:"environment_id"`
	Confirm       bool   `json:"confirm,omitempty"`
}

// EnvironmentEnvEntryResource mirrors internal/api's
// environmentEnvEntryResource: one resolved key inside
// EnvironmentCompareSide.Env. Value is only ever populated when Secret
// is false.
type EnvironmentEnvEntryResource struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty"`
	Secret bool   `json:"secret"`
}

// EnvironmentEnvDiffEntry mirrors internal/api's environmentEnvDiffEntry:
// one key that differs between A and B. Status is one of "only_in_a",
// "only_in_b", "changed", or "masked". A/B are only ever populated for a
// non-secret, present-on-both-sides "changed" entry or a non-secret
// present-on-one-side "only_in_a"/"only_in_b" entry: a secret-marked key
// never carries a value here, on either side.
type EnvironmentEnvDiffEntry struct {
	Key    string `json:"key"`
	Secret bool   `json:"secret"`
	Status string `json:"status"`
	A      string `json:"a,omitempty"`
	B      string `json:"b,omitempty"`
}

// EnvironmentCompareSide mirrors internal/api's environmentCompareSide:
// one side (A or B) of GET .../environments/compare's response.
type EnvironmentCompareSide struct {
	Environment EnvironmentResource           `json:"environment"`
	Env         []EnvironmentEnvEntryResource `json:"env"`
}

// EnvironmentCompareResource mirrors internal/api's
// environmentCompareResource, GET
// /api/v1/projects/{id}/environments/compare's response: each of two
// named environments' resolved effective env vars (organization,
// project, and environment shared-env tiers merged in
// internal/reconcile/application's resolveEnv precedence), secret values
// always redacted, plus the keys that differ between them.
type EnvironmentCompareResource struct {
	ProjectID string                    `json:"project_id"`
	A         EnvironmentCompareSide    `json:"a"`
	B         EnvironmentCompareSide    `json:"b"`
	Diff      []EnvironmentEnvDiffEntry `json:"diff"`
	Note      string                    `json:"note"`
}

// PreviewEnvironmentResource mirrors internal/api's
// previewEnvironmentResource (internal/api/preview_environments_handlers.go).
type PreviewEnvironmentResource struct {
	AppName      string `json:"app_name"`
	PRNumber     int    `json:"pr_number"`
	PreviewAppID string `json:"preview_app_id"`
	Branch       string `json:"branch"`
	HeadSHA      string `json:"head_sha"`
	Domain       string `json:"domain,omitempty"`
	Gated        bool   `json:"gated"`
	Status       string `json:"status"`
	StatusReason string `json:"status_reason,omitempty"`
	// State is running, not_running, asleep, stopped, expiring, removing or removal_failed,
	// or the status of a preview that is not live. Empty on an older server or when unknown.
	State string `json:"state,omitempty"`
	// MailURL is the dashboard path of the preview's mail inbox, set when the caller may read it.
	MailURL   string `json:"mail_url,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	Stale     bool   `json:"stale"`
	ExpiresAt string `json:"expires_at,omitempty"`
	Extended  bool   `json:"extended"`
	Stopped   bool   `json:"stopped"`
	IsFork    bool   `json:"is_fork"`
	HeadRepo  string `json:"head_repo,omitempty"`
	// EphemeralDatabases mirrors internal/api's own EphemeralDatabases
	// field: every disposable, preview-scoped database instance
	// provisioned for this preview (spec.Database.EphemeralInPreviews),
	// empty when none were declared or none opted in.
	EphemeralDatabases []PreviewEphemeralDatabaseResource `json:"ephemeral_databases,omitempty"`
	// DatabaseIsolations mirrors internal/api's own DatabaseIsolations
	// field: every isolated Postgres role provisioned on an existing
	// database for this preview (spec.Database.IsolatedInPreviews).
	DatabaseIsolations []PreviewDatabaseIsolationResource `json:"database_isolations,omitempty"`
	// DatabasesUnknown is true when they could not be read, so an empty list does not mean none.
	DatabasesUnknown bool `json:"databases_unknown,omitempty"`
}

// PreviewDatabaseIsolationResource mirrors internal/api's
// previewDatabaseIsolationResource (preview_environments_handlers.go).
// The role's password is never included here.
type PreviewDatabaseIsolationResource struct {
	SourceKey    string `json:"source_key"`
	DatabaseName string `json:"database_name"`
	RoleName     string `json:"role_name"`
	Isolated     bool   `json:"isolated"`
	Status       string `json:"status"`
	StatusReason string `json:"status_reason,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// PreviewEphemeralDatabaseResource mirrors internal/api's
// previewEphemeralDatabaseResource (preview_environments_handlers.go).
// Ready reuses AppStatusSummary's exact shape: it's computed the same
// way, from the same database.Controller reconcile conditions GET
// /api/v1/databases already summarizes per database.
type PreviewEphemeralDatabaseResource struct {
	SourceKey    string           `json:"source_key"`
	DatabaseName string           `json:"database_name"`
	Engine       string           `json:"engine"`
	Version      string           `json:"version"`
	Status       string           `json:"status"`
	StatusReason string           `json:"status_reason,omitempty"`
	Ready        AppStatusSummary `json:"ready"`
	CreatedAt    string           `json:"created_at"`
	UpdatedAt    string           `json:"updated_at"`
}

// SetPreviewSettingsRequest mirrors internal/api's
// setPreviewSettingsRequest (preview_environments_handlers.go). Both
// fields are optional pointers: nil means "leave the currently stored
// value unchanged," so SetPreviewEnabled and SetPreviewPostPRComments
// (client.go) can each touch just their own toggle without resetting the
// other back to false.
type SetPreviewSettingsRequest struct {
	Enabled        *bool `json:"enabled,omitempty"`
	PostPRComments *bool `json:"post_pr_comments,omitempty"`
	// PRCommentCommands and PRCommentCommandsForks gate /levelrail pull
	// request comment commands.
	PRCommentCommands      *bool `json:"pr_comment_commands,omitempty"`
	PRCommentCommandsForks *bool `json:"pr_comment_commands_forks,omitempty"`
}

// PreviewSettingsResource mirrors internal/api's previewSettingsResource:
// the resulting state of both preview-settings toggles after a
// SetPreviewSettingsRequest is applied.
type PreviewSettingsResource struct {
	Enabled                bool `json:"enabled"`
	PostPRComments         bool `json:"post_pr_comments"`
	PRCommentCommands      bool `json:"pr_comment_commands"`
	PRCommentCommandsForks bool `json:"pr_comment_commands_forks"`
}

// SweepPreviewEnvironmentsResult mirrors internal/api's
// sweepPreviewEnvironmentsResponse (preview_environments_sweep.go).
type SweepPreviewEnvironmentsResult struct {
	Swept int `json:"swept"`
}

// SetAutoRollbackRequest mirrors internal/api's setAutoRollbackRequest
// (deploys.go): PUT /api/v1/apps/{name}/auto-rollback's body.
type SetAutoRollbackRequest struct {
	Enabled bool `json:"enabled"`
}

// AutoRollbackSettingResource mirrors internal/api's
// autoRollbackSettingResource: both GET and PUT
// /api/v1/apps/{name}/auto-rollback's response, whether this app rolls
// itself back automatically the next time a crashloop alert rule fires.
type AutoRollbackSettingResource struct {
	Enabled bool `json:"enabled"`
}

// SetAutoRollbackSLOBurnRequest mirrors internal/api's
// setAutoRollbackSLOBurnRequest (deploys.go): PUT
// /api/v1/apps/{name}/auto-rollback-slo-burn's body. Mode is one of
// "off", "auto", "dry_run", "pause_for_human".
type SetAutoRollbackSLOBurnRequest struct {
	Mode string `json:"mode"`
}

// AutoRollbackSLOBurnSettingResource mirrors internal/api's
// autoRollbackSLOBurnSettingResource: both GET and PUT
// /api/v1/apps/{name}/auto-rollback-slo-burn's response, how this app
// reacts the next time a kind=slo_burn alert rule fires.
type AutoRollbackSLOBurnSettingResource struct {
	Mode string `json:"mode"`
}

// SetExecAccessRequest mirrors internal/api's setExecAccessRequest
// (exec.go): PUT /api/v1/apps/{name}/exec-access's body.
type SetExecAccessRequest struct {
	Enabled bool `json:"enabled"`
}

// ExecAccessResource mirrors internal/api's execAccessResource: both GET
// and PUT /api/v1/apps/{name}/exec-access's response, whether shell/exec
// access is even attempted for this app regardless of the caller's own
// IAM abilities. Default true, unlike AutoRollbackSettingResource.
type ExecAccessResource struct {
	Enabled bool `json:"enabled"`
}

// SetAppDatabaseRequest mirrors internal/api's setAppDatabaseRequest
// (apps_database.go). EnvVar and Field are both optional: the server
// defaults them ("DATABASE_URL"/"url") when left blank.
type SetAppDatabaseRequest struct {
	DatabaseName string `json:"database_name"`
	EnvVar       string `json:"env_var,omitempty"`
	Field        string `json:"field,omitempty"`
}

// AppDatabaseEnvRef mirrors internal/api's appDatabaseEnvRef: one env var's managed database value.
type AppDatabaseEnvRef struct {
	Database string `json:"database"`
	Field    string `json:"field"`
}

// AppDatabaseResource mirrors internal/api's appDatabaseResource:
// PUT /api/v1/apps/{name}/database's response body.
type AppDatabaseResource struct {
	AppName      string `json:"app_name,omitempty"`
	DatabaseName string `json:"database_name"`
	EnvVar       string `json:"env_var"`
	Field        string `json:"field"`
}

// CreateAppConnectionRequest mirrors internal/api's
// createAppConnectionRequest (apps_connections.go). Field and EnvVar are
// both optional: the server defaults Field to "url" and generates a
// collision-safe EnvVar (see defaultConnectionEnvVar's own doc comment)
// when left blank.
type CreateAppConnectionRequest struct {
	Database string `json:"database"`
	Field    string `json:"field,omitempty"`
	EnvVar   string `json:"env_var,omitempty"`
}

// AppConnectionResource mirrors internal/api's appConnectionResource:
// GET/POST /api/v1/apps/{name}/connections' wire shape for one
// DatabaseEnv entry, including a resolved-host preview so a caller can
// tell whether a connection is cross-node-capable without deploying.
type AppConnectionResource struct {
	EnvVar       string `json:"env_var"`
	DatabaseName string `json:"database_name"`
	Field        string `json:"field"`
	Host         string `json:"host"`
	MeshDNS      bool   `json:"mesh_dns"`
	NodeID       string `json:"node_id,omitempty"`
	CrossNode    bool   `json:"cross_node"`
}

// ConnectableDatabaseResource mirrors internal/api's
// connectableDatabaseResource: GET
// /api/v1/apps/{name}/connectable-databases' wire shape for one
// candidate database.
type ConnectableDatabaseResource struct {
	Name             string   `json:"name"`
	Engine           string   `json:"engine"`
	NodeID           string   `json:"node_id,omitempty"`
	CrossNode        bool     `json:"cross_node"`
	AlreadyConnected bool     `json:"already_connected"`
	ConnectedEnvVars []string `json:"connected_env_vars,omitempty"`
}

// AppEgressAllow mirrors internal/api's egressAllowResource: one host+port
// pair in an app's outbound network allowlist.
type AppEgressAllow struct {
	Host    string `json:"host"`
	Port    int    `json:"port"`
	PortEnd int    `json:"port_end,omitempty"`
}

// SetAppEgressPolicyRequest mirrors internal/api's setEgressPolicyRequest
// (apps_egress.go). Mode must be "allowlist" with at least one Allow
// entry; the server rejects anything else.
type SetAppEgressPolicyRequest struct {
	Mode  string           `json:"mode"`
	Allow []AppEgressAllow `json:"allow"`
}

// AppEgressPolicyResource mirrors internal/api's egressPolicyResource:
// GET/PUT /api/v1/apps/{name}/egress-policy's response body. Mode/Allow
// both empty means unconfigured, unrestricted egress, the default for
// every app that has never opted in.
type AppEgressPolicyResource struct {
	AppName string           `json:"app_name"`
	Mode    string           `json:"mode,omitempty"`
	Allow   []AppEgressAllow `json:"allow,omitempty"`
}

// NodeResource mirrors internal/api's nodeResource (internal/api/nodes.go).
type NodeResource struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Address         string     `json:"address,omitempty"`
	Status          string     `json:"status"`
	CertFingerprint string     `json:"cert_fingerprint,omitempty"`
	JoinedAt        *time.Time `json:"joined_at,omitempty"`
	LastSeenAt      *time.Time `json:"last_seen_at,omitempty"`
	// Schedulable is the cordon state: false means the node refuses new
	// placements while whatever's already running there keeps running.
	Schedulable           bool      `json:"schedulable"`
	AcceptsAppWorkloads   bool      `json:"accepts_app_workloads"`
	AcceptsBuildWorkloads bool      `json:"accepts_build_workloads"`
	Region                string    `json:"region,omitempty"`
	Provider              string    `json:"provider,omitempty"`
	Zone                  string    `json:"zone,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
	// BuildTrust is the builder tier: server, managed or personal.
	BuildTrust string `json:"build_trust,omitempty"`
	// AlertStatus is only set by GET /api/v1/nodes/{id} (a single-node
	// fetch), never the list endpoint; nil when telemetry isn't
	// configured on the control plane.
	AlertStatus *NodeAlertStatusResource `json:"alert_status,omitempty"`
	// IsLocal is true for the one node running the control plane process
	// itself, the only node with real disk/memory host metrics.
	IsLocal bool `json:"is_local"`
	// StatusReason is a machine-readable code for a status needing
	// operator action, e.g. "enrolled_never_connected".
	StatusReason string `json:"status_reason,omitempty"`
	// GPU is set when the node reported an NVIDIA GPU.
	GPU *NodeGPUResource `json:"gpu,omitempty"`
	// Cert and Agent mirror the node's agent certificate lifecycle and the
	// agent's self-reported build (node_cert.go in this package).
	Cert  *NodeCertResource  `json:"cert,omitempty"`
	Agent *NodeAgentResource `json:"agent,omitempty"`
	// Failure is set while the node has a live failure state.
	Failure *NodeFailureSummary `json:"failure,omitempty"`
	// PlacedApps, PlacedDatabases and Labels are set by the single-node fetch.
	PlacedApps      []string          `json:"placed_apps,omitempty"`
	PlacedDatabases []string          `json:"placed_databases,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	Taints          []NodeTaint       `json:"taints,omitempty"`
	// SSHHostKey is set while a changed ssh host key waits for an explicit accept.
	SSHHostKey *NodeSSHHostKey `json:"ssh_host_key,omitempty"`
	// Lifecycle is the one word state of the server, see ServerLifecycle.
	Lifecycle *ServerLifecycle `json:"lifecycle,omitempty"`
}

// NodeSSHHostKey is the pinned and pending ssh host key of a node.
type NodeSSHHostKey struct {
	NodeID        string     `json:"node_id,omitempty"`
	Pinned        string     `json:"pinned"`
	Pending       string     `json:"pending,omitempty"`
	PendingType   string     `json:"pending_type,omitempty"`
	PendingSeenAt *time.Time `json:"pending_seen_at,omitempty"`
	Mismatch      bool       `json:"mismatch"`
}

// NodeAlertStatusResource mirrors internal/api's nodeAlertStatusResource
// (internal/api/nodes.go): each field is "ok", "firing", or "unknown",
// a live re-evaluation of this one node's own standing for that
// node-scoped, platform-wide alert kind, not a rule's stored aggregate
// value.
type NodeAlertStatusResource struct {
	PatchStatus       string `json:"patch_status"`
	NodeDiskSpace     string `json:"node_disk_space"`
	NodeResourceUsage string `json:"node_resource_usage"`
}

// NodePatchStatusResource mirrors internal/api's nodePatchStatusResponse
// (internal/api/node_patch_status.go). Checked distinguishes "never
// checked" (Total/Security both zero-valued and meaningless) from
// checked-and-genuinely-up-to-date (Checked true, Total 0): callers must
// branch on Checked first.
type NodePatchStatusResource struct {
	Checked   bool       `json:"checked"`
	Total     int        `json:"total"`
	Security  int        `json:"security"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

// MeshPeerResource mirrors internal/api's meshPeerResource
// (internal/api/mesh.go): one WireGuard peer as this node's own device
// sees it, joined with the store's record of that node's identity. Live
// is false for a peer this control plane only knows about from the
// store (no live device peer entry for it yet), true for one the local
// device actually has, real UAPI-backed handshake data and all.
type MeshPeerResource struct {
	NodeID        string     `json:"node_id"`
	Name          string     `json:"name,omitempty"`
	PublicKey     string     `json:"public_key"`
	MeshAddress   string     `json:"mesh_address,omitempty"`
	Endpoint      string     `json:"endpoint,omitempty"`
	LastHandshake *time.Time `json:"last_handshake_at,omitempty"`
	Healthy       bool       `json:"healthy"`
	TransferRx    int64      `json:"transfer_rx_bytes"`
	TransferTx    int64      `json:"transfer_tx_bytes"`
	Live          bool       `json:"live"`
}

// MeshRotationResource mirrors internal/api's meshRotationResource: one
// key rotation's tracked confirmation state.
type MeshRotationResource struct {
	NodeID       string     `json:"node_id"`
	OldPublicKey string     `json:"old_public_key"`
	NewPublicKey string     `json:"new_public_key"`
	StartedAt    time.Time  `json:"started_at"`
	Confirmed    bool       `json:"confirmed"`
	ConfirmedAt  *time.Time `json:"confirmed_at,omitempty"`
}

// MeshStatusResource mirrors internal/api's meshStatusResource
// (GET /api/v1/mesh). Enabled is false only via a 501 response (mesh
// networking not turned on for this control plane at all), which
// GetMeshStatus surfaces as an error rather than a false-valued
// response, so in practice a caller that got a MeshStatusResource back
// at all always has Enabled true; the field is kept for parity with the
// wire response rather than assumed away.
type MeshStatusResource struct {
	Enabled     bool                  `json:"enabled"`
	Backend     string                `json:"backend,omitempty"`
	Interface   string                `json:"interface,omitempty"`
	LocalNodeID string                `json:"local_node_id,omitempty"`
	PublicKey   string                `json:"public_key,omitempty"`
	MeshAddress string                `json:"mesh_address,omitempty"`
	ListenPort  int                   `json:"listen_port,omitempty"`
	Peers       []MeshPeerResource    `json:"peers"`
	Rotation    *MeshRotationResource `json:"rotation,omitempty"`
}

// RotateKeyResponse mirrors internal/api's rotateKeyResponse
// (POST /api/v1/nodes/{id}/mesh/rotate-key).
type RotateKeyResponse struct {
	NodeID       string `json:"node_id"`
	OldPublicKey string `json:"old_public_key"`
	NewPublicKey string `json:"new_public_key"`
}

// RejoinMeshResponse mirrors internal/api's rejoinMeshResponse
// (POST /api/v1/nodes/{id}/mesh/rejoin).
type RejoinMeshResponse struct {
	NodeID    string `json:"node_id"`
	Requested bool   `json:"requested"`
}

// SystemStatusResource mirrors internal/api's systemStatusResponse
// (internal/api/status.go): DockerConnected/DockerError are this
// control plane's own local Docker daemon reachability, not a per-node
// signal (see docker_connected's own doc comment on internal/api/status.go
// for why: multi-node Docker reachability forwarding isn't wired yet).
type SystemStatusResource struct {
	SecretsConfigured   bool   `json:"secrets_configured"`
	TelemetryConfigured bool   `json:"telemetry_configured"`
	AlertsConfigured    bool   `json:"alerts_configured"`
	DataDirTotalBytes   int64  `json:"data_dir_total_bytes,omitempty"`
	DataDirFreeBytes    int64  `json:"data_dir_free_bytes,omitempty"`
	DockerConnected     bool   `json:"docker_connected"`
	DockerError         string `json:"docker_error,omitempty"`
	EngineKind          string `json:"engine_kind,omitempty"`
}

// DoctorCheckResource mirrors internal/api's doctorCheckResource: one
// preflight check's result (Status is "ok", "warn", "fail", or
// "unknown"). Fix/DocsPath are empty when the check is ok or has no
// single actionable command.
type DoctorCheckResource struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Message  string `json:"message"`
	Fix      string `json:"fix,omitempty"`
	DocsPath string `json:"docs_path,omitempty"`
	// Class is "incident" or "recommendation" for a check that is not ok.
	Class    string `json:"class,omitempty"`
	Group    string `json:"group,omitempty"`
	CheckID  string `json:"check_id,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	// NotApplicable is set by the CLI for a server finding that means nothing on the Mac's VM.
	NotApplicable bool `json:"not_applicable,omitempty"`
	// FixID and FixKind name the typed fix (auto, guided or manual) for a failing check.
	FixID   string `json:"fix_id,omitempty"`
	FixKind string `json:"fix_kind,omitempty"`
}

// SystemDoctorResource mirrors internal/api's systemDoctorResponse
// (internal/api/doctor.go): the "levelrail-cli doctor" preflight
// bundle, a superset of SystemStatusResource above. OK is false only
// when at least one check's Status is "fail"; "warn" doesn't affect it.
type SystemDoctorResource struct {
	OK     bool                  `json:"ok"`
	Checks []DoctorCheckResource `json:"checks"`
	// NotApplicable holds server findings the Mac VM sets aside.
	NotApplicable []DoctorCheckResource `json:"not_applicable,omitempty"`
	// Silenced counts muted failing or warning checks; they stay in Checks.
	Silenced int `json:"silenced,omitempty"`
}

// OpenAPIRouteResource mirrors internal/api's openAPISpecRoute exactly:
// one registered route plus, for a hand-annotated few, a worked
// request/response example (see internal/api/openapi.go).
type OpenAPIRouteResource struct {
	Method       string          `json:"method"`
	Path         string          `json:"path"`
	Ability      string          `json:"ability"`
	Group        string          `json:"group"`
	Handler      string          `json:"handler"`
	Description  string          `json:"description,omitempty"`
	RequestBody  json.RawMessage `json:"requestBody,omitempty"`
	ResponseBody json.RawMessage `json:"responseBody,omitempty"`
}

// OpenAPISpecResource mirrors internal/api's openAPISpec: the "levelrail-cli
// api-docs" and web API explorer's shared data source, generated at build
// time by scripts/gen-api-reference from the routes*.go registrations.
type OpenAPISpecResource struct {
	Version      int                    `json:"version"`
	Count        int                    `json:"count"`
	ExampleCount int                    `json:"exampleCount"`
	Routes       []OpenAPIRouteResource `json:"routes"`
}

// PipelineOIDCResource mirrors internal/api's oidcInfoResource: whether
// pipeline jobs can mint OIDC tokens on this control plane, and the URLs
// an operator wires into a cloud provider's OIDC trust policy.
type PipelineOIDCResource struct {
	Configured        bool   `json:"configured"`
	IssuerURL         string `json:"issuer_url,omitempty"`
	JWKSURL           string `json:"jwks_url,omitempty"`
	RotationSupported bool   `json:"rotation_supported"`
}

// PipelineOIDCRotation mirrors internal/api's rotatePipelineOIDCKeyResponse.
type PipelineOIDCRotation struct {
	OldKID        string    `json:"old_kid"`
	NewKID        string    `json:"new_kid"`
	RetireAt      time.Time `json:"retire_at"`
	RetiringCount int       `json:"retiring_count"`
}

// ControlPlaneBackup mirrors internal/cpbackup.Info: one control plane
// database snapshot.
type ControlPlaneBackup struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt string `json:"created_at"`
	SHA256    string `json:"sha256"`
	// VerifiedAt and VerifiedOK are set once the snapshot has been verified.
	VerifiedAt string `json:"verified_at,omitempty"`
	VerifiedOK *bool  `json:"verified_ok,omitempty"`
}

// ControlPlaneBackupCheck is one step of a backup verification.
type ControlPlaneBackupCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ControlPlaneBackupVerification mirrors internal/cpbackup.VerifyResult.
type ControlPlaneBackupVerification struct {
	Name       string                    `json:"name"`
	OK         bool                      `json:"ok"`
	Checks     []ControlPlaneBackupCheck `json:"checks"`
	VerifiedAt string                    `json:"verified_at"`
}

// SystemPruneResult mirrors internal/api's systemPruneResponse
// (internal/api/system_prune.go): everything POST /system/prune removed
// and how much space came back, per resource kind, plus any per-stage
// error that didn't stop the rest.
type SystemPruneResult struct {
	ContainersRemoved        []string `json:"containers_removed"`
	ContainersReclaimedBytes uint64   `json:"containers_reclaimed_bytes"`
	ImagesRemoved            []string `json:"images_removed"`
	ImagesReclaimedBytes     uint64   `json:"images_reclaimed_bytes"`
	VolumesRemoved           []string `json:"volumes_removed"`
	VolumesReclaimedBytes    uint64   `json:"volumes_reclaimed_bytes"`
	BuildCacheReclaimedBytes uint64   `json:"build_cache_reclaimed_bytes"`
	Errors                   []string `json:"errors,omitempty"`
}

// OrphanedVolumeResource mirrors internal/api's orphanedVolumeResource:
// one of this instance's own named Docker volumes that current desired
// state no longer references. SizeBytes is nil when the volume driver
// didn't report a size, never a fabricated 0.
type OrphanedVolumeResource struct {
	Name      string `json:"name"`
	SizeBytes *int64 `json:"size_bytes,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	// NodeID and NodeName are empty for the control plane's own server.
	NodeID      string `json:"node_id,omitempty"`
	NodeName    string `json:"node_name,omitempty"`
	MovedFrom   string `json:"moved_from,omitempty"`
	Unreachable bool   `json:"unreachable,omitempty"`
	Unverified  bool   `json:"unverified,omitempty"`
}

// SystemVolumeResource mirrors internal/api's systemVolumeResource.
type SystemVolumeResource struct {
	Name      string   `json:"name"`
	SizeBytes *int64   `json:"size_bytes,omitempty"`
	CreatedAt string   `json:"created_at,omitempty"`
	Owner     string   `json:"owner,omitempty"`
	Mounted   bool     `json:"mounted"`
	UsedBy    []string `json:"used_by,omitempty"`
	Protected bool     `json:"protected,omitempty"`
}

// DockerEventResource mirrors internal/api's dockerEventResource.
type DockerEventResource struct {
	Time     string `json:"time"`
	Type     string `json:"type"`
	Action   string `json:"action"`
	Name     string `json:"name"`
	App      string `json:"app,omitempty"`
	Node     string `json:"node,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Dropped  int    `json:"dropped,omitempty"`
}

// CleanupOrphanedVolumesRequest mirrors internal/api's
// cleanupOrphanedVolumesRequest: the exact, operator-confirmed set of
// volume names to remove.
type CleanupOrphanedVolumesRequest struct {
	Names []string `json:"names"`
	// NodeID is the server holding the names, empty for the control plane's own.
	NodeID string `json:"node_id,omitempty"`
}

// CleanupOrphanedVolumesResult mirrors internal/api's
// cleanupOrphanedVolumesResponse.
type CleanupOrphanedVolumesResult struct {
	Removed        []string `json:"removed"`
	ReclaimedBytes uint64   `json:"reclaimed_bytes"`
	Skipped        []string `json:"skipped,omitempty"`
	Errors         []string `json:"errors,omitempty"`
}

// ContainerPortResource mirrors internal/api's containerPortResource.
type ContainerPortResource struct {
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol"`
}

// ContainerResource mirrors internal/api's containerResource
// (internal/api/containers.go): every container on this node,
// Levelrail-managed or not. Read-only, no id: see that file's own doc
// comment on why a stop/restart action doesn't belong on this endpoint.
type ContainerResource struct {
	Name    string                  `json:"name"`
	Image   string                  `json:"image"`
	Running bool                    `json:"running"`
	Ports   []ContainerPortResource `json:"ports"`
	Managed bool                    `json:"managed"`
}

// UpdatesResource mirrors internal/api's updateStatusResource
// (internal/api/updates.go): the running version compared against
// GitHub's latest published release. LatestVersion/ReleaseURL/PublishedAt
// are all nil when no release has ever been published.
type UpdatesResource struct {
	CurrentVersion  string  `json:"current_version"`
	LatestVersion   *string `json:"latest_version"`
	UpdateAvailable bool    `json:"update_available"`
	ReleaseURL      *string `json:"release_url"`
	PublishedAt     *string `json:"published_at"`
	ReleaseKind     string  `json:"release_kind,omitempty"`
	Channel         string  `json:"channel,omitempty"`
	Image           *string `json:"image,omitempty"`
}

// ChangelogEntryResource mirrors internal/api's changelogEntryResource:
// one released version's notes.
type ChangelogEntryResource struct {
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Bullets []string `json:"bullets"`
}

// ChangelogResource mirrors internal/api's changelogResource
// (GET /api/v1/changelog): the running version plus the most recent
// entries parsed from the repo's own CHANGELOG.md.
type ChangelogResource struct {
	CurrentVersion string                   `json:"current_version"`
	Entries        []ChangelogEntryResource `json:"entries"`
}

// RotateMasterKeyRequest mirrors internal/api's rotateMasterKeyRequest:
// the new master key, read from a file or stdin by the CLI so it never
// appears as a bare command-line argument.
type RotateMasterKeyRequest struct {
	NewMasterKey string       `json:"newMasterKey"`
	StepUp       *StepUpProof `json:"step_up,omitempty"`
	DryRun       bool         `json:"dryRun,omitempty"`
}

// MasterKeyDryRunCheck is one readiness check of a master key rotation dry run.
type MasterKeyDryRunCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// MasterKeyDryRunResult mirrors internal/api's masterKeyDryRunResponse.
type MasterKeyDryRunResult struct {
	DryRun bool                   `json:"dryRun"`
	OK     bool                   `json:"ok"`
	Checks []MasterKeyDryRunCheck `json:"checks"`
}

// RotateMasterKeyResult mirrors internal/api's rotateMasterKeyResponse.
// Warning is non-empty exactly when the operator has a required
// follow-up before the control plane's next restart: either the master
// key is env-sourced (update APP_MASTER_KEY out of band) or the file
// write itself failed (update the key file by hand).
type RotateMasterKeyResult struct {
	RotatedAt       time.Time           `json:"rotatedAt"`
	PersistedToFile bool                `json:"persistedToFile"`
	Warning         string              `json:"warning,omitempty"`
	Rebind          *SecretRebindResult `json:"rebind,omitempty"`
}

// SecretBindingStatus mirrors internal/api's secretBindingResponse.
type SecretBindingStatus struct {
	Total  int `json:"total"`
	Bound  int `json:"bound"`
	Legacy int `json:"legacy"`
}

// SecretRebindFailure names one slot a rebind could not bind.
type SecretRebindFailure struct {
	Owner  string `json:"owner"`
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// SecretRebindResult mirrors internal/api's secretRebindResponse.
type SecretRebindResult struct {
	Scanned      int                   `json:"scanned"`
	Rebound      int                   `json:"rebound"`
	AlreadyBound int                   `json:"alreadyBound"`
	Changed      int                   `json:"changed"`
	FailedCount  int                   `json:"failedCount"`
	Failed       []SecretRebindFailure `json:"failed"`
	Remaining    int                   `json:"remaining"`
}

// SetNodeWorkloadsRequest mirrors internal/api's setNodeWorkloadsRequest:
// a full replace of both fields, not a partial patch.
type SetNodeWorkloadsRequest struct {
	AcceptsAppWorkloads   bool `json:"accepts_app_workloads"`
	AcceptsBuildWorkloads bool `json:"accepts_build_workloads"`
}

// CreateNodeJoinTokenResponse mirrors internal/api's
// createNodeJoinTokenResponse: a join token's one and only plaintext
// appearance, the same "shown once, never recoverable again" shape a
// created API token uses.
type CreateNodeJoinTokenResponse struct {
	Token            string        `json:"token"`
	ExpiresAt        time.Time     `json:"expires_at"`
	CAFingerprint    string        `json:"ca_fingerprint,omitempty"`
	ControlPlaneAddr string        `json:"control_plane_addr,omitempty"`
	JoinCommands     *JoinCommands `json:"join_commands,omitempty"`
}

// DrainNodeResponse mirrors internal/api's drainNodeResponse. A partial
// failure is not itself a Go error from DrainNode: it comes back as a
// successful response with Errors populated, naming exactly which
// resource didn't move so the caller can retry just that one.
type DrainNodeResponse struct {
	TargetNodeID   string   `json:"target_node_id"`
	MovedServices  []string `json:"moved_services"`
	MovedDatabases []string `json:"moved_databases"`
	Errors         []string `json:"errors,omitempty"`
	AutoPlaced     bool     `json:"auto_placed,omitempty"`
	// Warnings lists checks that could not run, so the drain may be incomplete.
	Warnings []string `json:"warnings,omitempty"`
	// Blocked names apps and models left on the node, with the reason.
	Blocked []DrainBlockedResource `json:"blocked,omitempty"`
}

// DrainBlockedResource mirrors internal/api's drainBlocked.
type DrainBlockedResource struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// DiagnosisSignal mirrors internal/api's diagnosisSignalResource: one
// piece of evidence a diagnosis signature matched against.
type DiagnosisSignal struct {
	Source  string `json:"source"`
	Excerpt string `json:"excerpt"`
}

// DiagnosisResource mirrors internal/api's diagnosisResource
// (internal/api/diagnose.go): GET /api/v1/apps/{name}/diagnose's
// response, a deterministic explanation of a deploy failure or
// crashloop synthesized from internal/diagnose, never from an external
// model.
type DiagnosisResource struct {
	Explanation     string            `json:"explanation"`
	Suggestion      string            `json:"suggestion"`
	Confidence      string            `json:"confidence"`
	MatchedSignals  []DiagnosisSignal `json:"matched_signals"`
	DeployAttemptID string            `json:"deploy_attempt_id,omitempty"`
	Causes          []DiagnosisCause  `json:"causes,omitempty"`
	Fixable         bool              `json:"fixable,omitempty"`
	Failure         *DeployFailure    `json:"failure,omitempty"`

	// RecentChanges is what changed on the app shortly before the diagnosis.
	RecentChanges *RecentChangesResource `json:"recent_changes,omitempty"`
}

// DimensionRecommendationResource mirrors internal/api's
// dimensionRecommendationResource
// (internal/api/resource_recommendation.go): one resource dimension's
// (memory or cpu) right-sizing suggestion. CurrentLimit/SuggestedLimit
// are bytes for memory, nano-CPUs for cpu, the same raw-unit convention
// AppResource.Resources already uses. Action is "" when there isn't
// enough data, or no limit is currently set, to responsibly suggest a
// change.
type DimensionRecommendationResource struct {
	Dimension      string  `json:"dimension"`
	SampleCount    int     `json:"sample_count"`
	DataSufficient bool    `json:"data_sufficient"`
	Confidence     string  `json:"confidence"`
	CurrentLimit   int64   `json:"current_limit"`
	P95Usage       float64 `json:"p95_usage"`
	P99Usage       float64 `json:"p99_usage"`
	SuggestedLimit int64   `json:"suggested_limit"`
	Action         string  `json:"action,omitempty"`
	Reason         string  `json:"reason"`
}

// ResourceRecommendationResource mirrors internal/api's
// resourceRecommendationResource: the shared response shape for both
// GET /api/v1/apps/{name}/resource-recommendation
// (internal/api/resource_recommendation.go) and
// GET /api/v1/databases/{name}/resource-recommendation
// (internal/api/database_resource_recommendation.go), a deterministic
// memory/CPU right-sizing suggestion synthesized from internal/rightsizing
// over the resource's own historical usage samples, never from an
// external model, and never applied automatically. ServiceName holds the
// app or database name either way.
type ResourceRecommendationResource struct {
	ServiceName    string                          `json:"service_name"`
	LookbackWindow string                          `json:"lookback_window"`
	LookbackLabel  string                          `json:"lookback_label,omitempty"`
	Memory         DimensionRecommendationResource `json:"memory"`
	CPU            DimensionRecommendationResource `json:"cpu"`
	OOMDetectedAt  string                          `json:"oom_detected_at,omitempty"`
	OOMExcerpt     string                          `json:"oom_excerpt,omitempty"`

	EstimatedMonthlySavingUSD float64 `json:"estimated_monthly_saving_usd,omitempty"`
	SavingProvider            string  `json:"saving_provider,omitempty"`
}

// CostEstimateProviderResource mirrors internal/api's
// costEstimateProviderResource: one reference provider's resulting
// monthly estimate.
type CostEstimateProviderResource struct {
	Key            string  `json:"key"`
	Label          string  `json:"label"`
	CPUCostUSD     float64 `json:"cpu_cost_usd"`
	MemoryCostUSD  float64 `json:"memory_cost_usd"`
	TotalUSD       float64 `json:"total_usd"`
	MinimumApplied bool    `json:"minimum_applied"`
}

// CostEstimateResource mirrors internal/api's costEstimateResource: the
// response shape for GET /api/v1/apps/{name}/cost-estimate
// (internal/api/cost_estimate.go), a deterministic "what this would
// cost elsewhere" estimate (internal/costestimate) derived from the
// app's declared or observed CPU/memory. Note always restates that
// this is an estimate, not a real bill.
type CostEstimateResource struct {
	ServiceName string                         `json:"service_name"`
	VCPUCores   float64                        `json:"vcpu_cores"`
	MemoryGiB   float64                        `json:"memory_gib"`
	CPUBasis    string                         `json:"cpu_basis"`
	MemoryBasis string                         `json:"memory_basis"`
	Providers   []CostEstimateProviderResource `json:"providers"`
	Note        string                         `json:"note"`
}

// CapacityForecastMetric mirrors internal/api's capacityForecastMetric:
// one resource's (disk or memory) rough days-until-full projection from
// internal/forecast's ordinary-least-squares trend fit. Absent (nil)
// from NodeCapacityForecastResource whenever the fitted trend is flat
// or improving, or there isn't enough history yet, never a zero-value
// struct with DaysUntilFull: 0.
type CapacityForecastMetric struct {
	CurrentUsedBytes float64   `json:"current_used_bytes"`
	TotalBytes       float64   `json:"total_bytes"`
	SlopeBytesPerDay float64   `json:"slope_bytes_per_day"`
	DaysUntilFull    float64   `json:"days_until_full"`
	ProjectedFullAt  time.Time `json:"projected_full_at"`
	SampleCount      int       `json:"sample_count"`
	CoverageWindow   string    `json:"coverage_window"`
}

// NodeCapacityForecastResource mirrors internal/api's
// nodeCapacityForecastResponse: GET
// /api/v1/nodes/{id}/capacity-forecast's wire shape. Note is always
// present, a plain-English restatement of this being a rough trend
// projection, not a guarantee.
type NodeCapacityForecastResource struct {
	NodeID         string                  `json:"node_id"`
	LookbackWindow string                  `json:"lookback_window"`
	Disk           *CapacityForecastMetric `json:"disk,omitempty"`
	Memory         *CapacityForecastMetric `json:"memory,omitempty"`
	Note           string                  `json:"note"`
}

// AlertRuleResource mirrors internal/api's ruleResource
// (internal/api/alerts.go). Threshold-kind fields (Metric, Comparator,
// Threshold, ForDuration) and crashloop-kind fields
// (RestartCountThreshold, RestartWindow) are both present on the wire;
// only the ones matching Kind are meaningful, mirroring alerting.Rule's
// own shape. A kind=cert_expiry rule uses neither group: it watches
// every stored certificate platform-wide, not this rule's own
// resource_id.
type AlertRuleResource struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	ResourceID string `json:"resource_id,omitempty"`
	ChannelID  string `json:"channel_id,omitempty"`

	Metric      string  `json:"metric,omitempty"`
	Comparator  string  `json:"comparator,omitempty"`
	Threshold   float64 `json:"threshold"`
	ForDuration string  `json:"for_duration,omitempty"`

	RestartCountThreshold int    `json:"restart_count_threshold"`
	RestartWindow         string `json:"restart_window,omitempty"`

	ScheduledTaskID string `json:"scheduled_task_id,omitempty"`

	// BackupResourceKind/BackupDatabaseName/BackupServiceName/
	// BackupVolumeName are kind=backup_missing-only: see
	// CreateAlertRuleRequest's own doc comment.
	BackupResourceKind string `json:"backup_resource_kind,omitempty"`
	BackupDatabaseName string `json:"backup_database_name,omitempty"`
	BackupServiceName  string `json:"backup_service_name,omitempty"`
	BackupVolumeName   string `json:"backup_volume_name,omitempty"`

	SLO     *AlertSLOConfig `json:"slo,omitempty"`
	LogRule *AlertLogRule   `json:"log_rule,omitempty"`

	NotifyURL  string `json:"notify_url,omitempty"`
	NotifyKind string `json:"notify_kind,omitempty"`
	Enabled    bool   `json:"enabled"`
	// OwnEnabled is response-only: the rule's stored flag, ignoring a paused channel.
	OwnEnabled *bool `json:"own_enabled,omitempty"`

	// Warnings are response-only, non-blocking problems with the saved rule.
	Warnings []string `json:"warnings,omitempty"`

	Severity            string            `json:"severity,omitempty"`
	Labels              map[string]string `json:"labels,omitempty"`
	ConsecutiveFailures int               `json:"consecutive_failures,omitempty"`
	FlapThreshold       int               `json:"flap_threshold,omitempty"`
	FlapWindow          string            `json:"flap_window,omitempty"`
	EscalateChannelID   string            `json:"escalate_channel_id,omitempty"`
	EscalateAfter       string            `json:"escalate_after,omitempty"`
	Runbook             string            `json:"runbook,omitempty"`
	Action              string            `json:"action,omitempty"`
	Silenced            bool              `json:"silenced,omitempty"`
	SilencedBy          string            `json:"silenced_by,omitempty"`

	Firing          bool       `json:"firing,omitempty"`
	PendingSince    *time.Time `json:"pending_since,omitempty"`
	FiringSince     *time.Time `json:"firing_since,omitempty"`
	LastEvaluatedAt *time.Time `json:"last_evaluated_at,omitempty"`
	LastValue       *float64   `json:"last_value,omitempty"`
}

// DeployNotifyTargetResource mirrors internal/api's deployTargetResource
// (internal/api/deploy_notify_targets.go). NotifyURL/NotifyKind are
// always the resolved values from the attached channel, response-only.
type DeployNotifyTargetResource struct {
	ID         string `json:"id,omitempty"`
	ResourceID string `json:"resource_id,omitempty"`
	ChannelID  string `json:"channel_id,omitempty"`
	NotifyURL  string `json:"notify_url,omitempty"`
	NotifyKind string `json:"notify_kind,omitempty"`
	Enabled    bool   `json:"enabled"`
}

// CreateDeployNotifyTargetRequest mirrors internal/api's
// createDeployTargetRequest: attach an already-connected channel by ID.
type CreateDeployNotifyTargetRequest struct {
	ChannelID string `json:"channel_id"`
	Enabled   bool   `json:"enabled"`
}

// MetricPointResource mirrors internal/api's metricPoint
// (internal/api/metrics.go): one aggregated bucket of a queried metric.
type MetricPointResource struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
	Count     int       `json:"count"`
}

// AppMetricsResource mirrors internal/api's metricsResponse
// (internal/api/metrics.go).
type AppMetricsResource struct {
	Metric  string                 `json:"metric"`
	Points  []MetricPointResource  `json:"points"`
	Markers []MetricMarkerResource `json:"markers,omitempty"`
}

// MetricMarkerResource is one deploy, rollback or config change in a metrics window.
type MetricMarkerResource struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	DeployID string    `json:"deploy_id"`
	Commit   string    `json:"commit,omitempty"`
	Actor    string    `json:"actor,omitempty"`
}

// AppResourceUsageResource mirrors internal/api's
// appResourceUsageResource (internal/api/app_resource_usage.go): one
// app's latest known CPU/memory/network reading, for the dashboard's
// "what's consuming the most resources right now" ranking. A nil field
// means telemetry has never recorded that metric for this app yet, not
// zero usage.
type AppResourceUsageResource struct {
	Name             string   `json:"name"`
	Kind             string   `json:"kind,omitempty"`
	CPUPercent       *float64 `json:"cpu_percent,omitempty"`
	MemoryUsageBytes *float64 `json:"memory_usage_bytes,omitempty"`
	MemoryLimitBytes *float64 `json:"memory_limit_bytes,omitempty"`
	NetworkRxBytes   *float64 `json:"network_rx_bytes,omitempty"`
	NetworkTxBytes   *float64 `json:"network_tx_bytes,omitempty"`
	DiskReadBytes    *float64 `json:"disk_read_bytes,omitempty"`
	DiskWriteBytes   *float64 `json:"disk_write_bytes,omitempty"`
}

// NodeMetricsResource mirrors internal/api's nodeMetricsResponse
// (internal/api/node_metrics.go): AppMetricsResource's fields plus
// ResourceCount, how many of the node's placed services actually
// contributed a sample to this response.
type NodeMetricsResource struct {
	Metric        string                `json:"metric"`
	Points        []MetricPointResource `json:"points"`
	ResourceCount int                   `json:"resource_count"`
}

// NodeResourceUsageResource mirrors internal/api's
// nodeResourceUsageResource (internal/api/node_resource_usage.go): one
// node's latest known CPU/memory/disk reading. CPUPercent/
// MemoryUsageBytes are the sum of every placed service's latest sample,
// not a true host read; MemoryTotalBytes/DiskUsedBytes/DiskTotalBytes
// are real host reads but (today) only ever populated for the node
// running the control plane itself. A nil field means no data yet, not
// zero usage.
type NodeResourceUsageResource struct {
	// HostCPUBusyPercent and HostCPUStealPercent are nil when unknown.
	HostCPUBusyPercent   *float64 `json:"host_cpu_busy_percent,omitempty"`
	HostCPUStealPercent  *float64 `json:"host_cpu_steal_percent,omitempty"`
	NodeID               string   `json:"node_id"`
	Name                 string   `json:"name"`
	IsLocal              bool     `json:"is_local"`
	CPUPercent           *float64 `json:"cpu_percent,omitempty"`
	MemoryUsageBytes     *float64 `json:"memory_usage_bytes,omitempty"`
	MemoryTotalBytes     *float64 `json:"memory_total_bytes,omitempty"`
	MemoryAvailableBytes *float64 `json:"memory_available_bytes,omitempty"`
	DiskUsedBytes        *float64 `json:"disk_used_bytes,omitempty"`
	DiskTotalBytes       *float64 `json:"disk_total_bytes,omitempty"`

	LevelrailMemoryBytes       *float64                `json:"levelrail_memory_bytes,omitempty"`
	OtherContainersMemoryBytes *float64                `json:"other_containers_memory_bytes,omitempty"`
	OtherContainers            []UnmanagedContainerUse `json:"other_containers,omitempty"`
	SystemMemoryBytes          *float64                `json:"system_memory_bytes,omitempty"`
}

// UnmanagedContainerUse is one running container the platform does not manage.
type UnmanagedContainerUse struct {
	Name        string  `json:"name"`
	MemoryBytes float64 `json:"memory_bytes"`
}

// FleetResourceUsageRollup mirrors internal/api's
// fleetResourceUsageRollup: fleet-wide sums, with *Percent fields only
// computed from nodes that actually reported a capacity figure (see
// NodesWithMemoryCapacity/NodesWithDiskCapacity).
type FleetResourceUsageRollup struct {
	NodeCount               int      `json:"node_count"`
	TotalCPUPercent         *float64 `json:"total_cpu_percent,omitempty"`
	TotalMemoryUsageBytes   *float64 `json:"total_memory_usage_bytes,omitempty"`
	TotalMemoryBytes        *float64 `json:"total_memory_bytes,omitempty"`
	MemoryUsedPercent       *float64 `json:"memory_used_percent,omitempty"`
	NodesWithMemoryCapacity int      `json:"nodes_with_memory_capacity"`
	TotalDiskUsedBytes      *float64 `json:"total_disk_used_bytes,omitempty"`
	TotalDiskBytes          *float64 `json:"total_disk_bytes,omitempty"`
	DiskUsedPercent         *float64 `json:"disk_used_percent,omitempty"`
	NodesWithDiskCapacity   int      `json:"nodes_with_disk_capacity"`
}

// FleetResourceUsageResource mirrors internal/api's
// fleetResourceUsageResponse: one row per node plus the fleet-wide
// rollup, GET /api/v1/nodes/resource-usage's full body.
type FleetResourceUsageResource struct {
	Nodes []NodeResourceUsageResource `json:"nodes"`
	Fleet FleetResourceUsageRollup    `json:"fleet"`
}

// AuditLogEntryResource mirrors internal/api's auditLogEntryResource
// (internal/api/audit.go).
type AuditLogEntryResource struct {
	ID         string `json:"id"`
	ActorType  string `json:"actor_type"`
	ActorID    string `json:"actor_id"`
	ActorName  string `json:"actor_name"`
	Ability    string `json:"ability"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	StatusCode int    `json:"status_code"`
	RemoteAddr string `json:"remote_addr"`
	CreatedAt  string `json:"created_at"`
	ClientKind string `json:"client_kind"`
	// AgentName labels the AI agent behind the token; AgentClient is the
	// self-reported MCP client name and version.
	AgentName   string `json:"agent_name,omitempty"`
	AgentClient string `json:"agent_client,omitempty"`
	// Action and Detail are set on lifecycle rows only.
	Action string          `json:"action,omitempty"`
	Detail json.RawMessage `json:"detail,omitempty"`
}

// ListAuditLogOptions is ListAuditLog's and DownloadAuditLogCSVPage's shared
// query input, mirroring GET /api/v1/audit-log's own ?limit/?before/
// ?path/?method/?client_kind params (internal/api/audit.go). Zero values
// omit the param, the same convention ListBackupsOptions establishes.
type ListAuditLogOptions struct {
	Limit      int
	Before     string
	Path       string
	PathUnder  string // the path and everything below it
	Method     string
	ClientKind string
	Search     string // case-insensitive substring across actor, ability, method, path, remote addr
	FailedOnly bool   // only entries with status_code >= 400
	Agent      string // only entries made with a token labeled with this agent name
	AgentID    string // only entries made with this agent's tokens
	Resource   string // "domain:<name>", "zone:<name>" or "app:<name>"
	Actions    string // comma separated action prefixes, e.g. "dns_record.,domain."
	Since      string // RFC3339, inclusive lower bound on created_at
	Until      string // RFC3339, exclusive upper bound on created_at
	Actor      string // exact actor name
}

// PurgeAuditLogResult is POST /api/v1/audit-log/purge's response shape
// (internal/api/audit_retention.go's purgeAuditLogResponse).
type PurgeAuditLogResult struct {
	Deleted int64 `json:"deleted"`
}

// AuditChainProblem mirrors store.AuditChainProblem.
type AuditChainProblem struct {
	Seq    int64  `json:"seq"`
	Reason string `json:"reason"`
}

// AuditChainReport mirrors store.AuditChainReport.
type AuditChainReport struct {
	OK           bool                `json:"ok"`
	Checked      int                 `json:"checked"`
	Head         int64               `json:"head"`
	Checkpoints  int                 `json:"checkpoints"`
	Unverified   int                 `json:"unverified"`
	Unchained    int                 `json:"unchained"`
	Problems     []AuditChainProblem `json:"problems"`
	HeadHash     string              `json:"head_hash,omitempty"`
	ChainOK      bool                `json:"chain_ok"`
	Outside      int                 `json:"problems_outside_range,omitempty"`
	RangeEnd     int64               `json:"range_end,omitempty"`
	RangeEndHash string              `json:"range_end_hash,omitempty"`
}

// AuditAnchor mirrors store.AuditAnchor: one signed chain head, no row content.
type AuditAnchor struct {
	Version int    `json:"v"`
	Seq     int64  `json:"seq"`
	Hash    string `json:"hash"`
	At      string `json:"at"`
	Sig     string `json:"sig"`
}

// AuditAnchorStatus mirrors auditanchor.Status: the webhook export state.
type AuditAnchorStatus struct {
	Enabled         bool   `json:"enabled"`
	LastExportedSeq int64  `json:"last_exported_seq"`
	LastExportedAt  string `json:"last_exported_at,omitempty"`
	LastError       string `json:"last_error,omitempty"`
	LastErrorAt     string `json:"last_error_at,omitempty"`
	Exported        int64  `json:"exported"`
	Failed          int64  `json:"failed"`
	Dropped         int64  `json:"dropped"`
	Queued          int    `json:"queued"`
}

// AuditAnchorKey mirrors auditanchor.KeyInfo: the public half only.
type AuditAnchorKey struct {
	Algorithm   string `json:"algorithm"`
	KeyID       string `json:"key_id"`
	PublicKey   string `json:"public_key"`
	Fingerprint string `json:"fingerprint"`
	InstallID   string `json:"install_id"`
}

// AuditAnchorReport mirrors store.AuditAnchorReport.
type AuditAnchorReport struct {
	OK         bool                `json:"ok"`
	Checked    int                 `json:"checked"`
	Matched    int                 `json:"matched"`
	Compacted  int                 `json:"compacted"`
	Unverified int                 `json:"unverified"`
	LiveHead   int64               `json:"live_head"`
	Problems   []AuditChainProblem `json:"problems"`
}

// DeployAttemptResource mirrors internal/api's deployAttemptResource
// (internal/api/deploy_attempts.go): one row of GET
// /api/v1/apps/{name}/deploy-attempts, additive to the reconcile
// conditions GetDeployStatus already returns, not a replacement for it.
type DeployAttemptResource struct {
	// DeployURL is the attempt's own immutable address while a retained copy exists.
	DeployURL   string     `json:"deploy_url,omitempty"`
	Live        bool       `json:"live,omitempty"`
	ID          string     `json:"id"`
	ServiceName string     `json:"service_name"`
	Image       string     `json:"image"`
	CommitSHA   string     `json:"commit_sha,omitempty"`
	Source      string     `json:"source,omitempty"`
	Status      string     `json:"status"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at,omitempty"`
	Error       string     `json:"error,omitempty"`
	// DetectedFramework is the wizard's pre-flight detection result for
	// this build, e.g. "Node.js"; empty when detection was skipped
	// (a CLI or webhook-triggered build) or found nothing buildable.
	DetectedFramework string `json:"detected_framework,omitempty"`

	Branch        string `json:"branch,omitempty"`
	CommitMessage string `json:"commit_message,omitempty"`
	Author        string `json:"author,omitempty"`
	Trigger       string `json:"trigger,omitempty"`

	ImageDigest    string `json:"image_digest,omitempty"`
	DigestReason   string `json:"digest_reason,omitempty"`
	RolloutState   string `json:"rollout_state,omitempty"`
	RunningImageID string `json:"running_image_id,omitempty"`
	Sequence       int64  `json:"sequence,omitempty"`
	Reason         string `json:"reason,omitempty"`

	QueuedAt      *time.Time `json:"queued_at,omitempty"`
	QueuePosition int        `json:"queue_position,omitempty"`
	WaitReason    string     `json:"wait_reason,omitempty"`
	// WaitingForNode is set while the deploy waits for its offline server to reconnect.
	WaitingForNode *NodeWait `json:"waiting_for_node,omitempty"`
	BlockedBy      string    `json:"blocked_by,omitempty"`
	SupersededBy   string    `json:"superseded_by,omitempty"`
	CanceledBy     string    `json:"canceled_by,omitempty"`
	RerunOf        string    `json:"rerun_of,omitempty"`
	// Retry is set when the deploy is an automatic retry of a network or rate limit failure.
	Retry *DeployRetry `json:"retry,omitempty"`
	// Pinned is true when retention keeps this deploy and its image.
	Pinned       bool        `json:"pinned,omitempty"`
	Note         string      `json:"note,omitempty"`
	SBOMPackages *int        `json:"sbom_packages,omitempty"`
	VulnCounts   *VulnCounts `json:"vuln_counts,omitempty"`
	// Failure classifies why the deploy failed or is blocked; absent otherwise.
	Failure *DeployFailure `json:"failure,omitempty"`
	// RegistryPullDenied is the server's proof that the image pull was refused.
	RegistryPullDenied bool `json:"registry_pull_denied,omitempty"`
	// ControlPlaneCause is the retryable cause the control plane's own text proves; app logs never set it.
	ControlPlaneCause string `json:"control_plane_cause,omitempty"`
	// Outcome is in_progress, healthy, failed, canceled, superseded or
	// blocked; OutcomeReason is the one-line why.
	Outcome       string `json:"outcome,omitempty"`
	OutcomeReason string `json:"outcome_reason,omitempty"`
	// RolloutCrashLoopRestarts is the server's crash-loop failure threshold.
	RolloutCrashLoopRestarts int `json:"rollout_crash_loop_restarts,omitempty"`
	// Phase is the stored attempt status when GetDeploy reports a derived
	// Status (building, rolling_out, failed).
	Phase string `json:"phase,omitempty"`
	// Provenance is the attested builder and source commit, unsigned display data.
	Provenance *DeployProvenance `json:"provenance,omitempty"`
}

// DeployProvenance mirrors internal/api's deployProvenanceResource.
type DeployProvenance struct {
	Builder   string `json:"builder,omitempty"`
	SourceURI string `json:"source_uri,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Match     *bool  `json:"match,omitempty"`
}

// DeployRetry mirrors internal/api's retryResource.
type DeployRetry struct {
	Attempt int        `json:"attempt"`
	Max     int        `json:"max"`
	Code    string     `json:"code"`
	NextAt  *time.Time `json:"next_at,omitempty"`
}

// DeployCompareChanges is the packages, image size and migration part of a compare.
type DeployCompareChanges struct {
	Packages   DeployComparePackages   `json:"packages"`
	ImageSize  *DeployCompareImageSize `json:"image_size,omitempty"`
	Migrations []string                `json:"migrations"`
}

// DeployComparePackages is the package diff between two deploys, or why there is none.
type DeployComparePackages struct {
	State     string                `json:"state"`
	Note      string                `json:"note,omitempty"`
	Added     []DeployComparePkg    `json:"added"`
	Removed   []DeployComparePkg    `json:"removed"`
	Changed   []DeployComparePkgMod `json:"changed"`
	Truncated bool                  `json:"truncated"`
}

// DeployComparePkg is one package that appeared or disappeared.
type DeployComparePkg struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Type    string `json:"type,omitempty"`
}

// DeployComparePkgMod is one package whose version changed.
type DeployComparePkgMod struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	From string `json:"from"`
	To   string `json:"to"`
}

// DeployCompareImageSize is the image size on each side of a compare.
type DeployCompareImageSize struct {
	FromBytes  int64  `json:"from_bytes"`
	ToBytes    int64  `json:"to_bytes"`
	DeltaBytes int64  `json:"delta_bytes"`
	Note       string `json:"note,omitempty"`
}

// DeployFailure mirrors internal/failure's Failure: the structured cause of a
// failed or blocked deploy, identical across the API, CLI and MCP.
type DeployFailure struct {
	Code         string             `json:"code"`
	Cause        string             `json:"cause"`
	FailingStep  string             `json:"failing_step,omitempty"`
	LogExcerpt   string             `json:"log_excerpt,omitempty"`
	SuggestedFix string             `json:"suggested_fix"`
	DocsURL      string             `json:"docs_url"`
	Retryable    bool               `json:"retryable"`
	Fixes        []DeployFailureFix `json:"fixes,omitempty"`
	DeployID     string             `json:"deploy_id"`
	App          string             `json:"app"`
	At           time.Time          `json:"at"`
}

// DeployFailureFix mirrors internal/failure.Fix.
type DeployFailureFix struct {
	Code   string `json:"code"`
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	Hint   string `json:"hint"`
	Match  string `json:"match"`
}

// CancelSupersededResource mirrors internal/api's cancelSupersededResource.
type CancelSupersededResource struct {
	Enabled bool `json:"enabled"`
}

// RollbackToRequest is the optional body of POST .../deploys/{id}/rollback.
type RollbackToRequest struct {
	QueueWhileOffline bool   `json:"queue_while_offline,omitempty"`
	Confirm           bool   `json:"confirm,omitempty"`
	OverrideFreeze    bool   `json:"override_freeze,omitempty"`
	OverrideReason    string `json:"override_reason,omitempty"`
}

// FreezeWindowResource mirrors internal/api's freezeWindowResource.
type FreezeWindowResource struct {
	ID       string `json:"id,omitempty"`
	Cron     string `json:"cron"`
	Duration string `json:"duration"`
	Timezone string `json:"timezone,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Scope    string `json:"scope,omitempty"`
}

// DeployFreezeResource mirrors internal/api's deployFreezeResource.
type DeployFreezeResource struct {
	Windows   []FreezeWindowResource `json:"windows"`
	Inherited []FreezeWindowResource `json:"inherited,omitempty"`
	Status    struct {
		Frozen bool       `json:"frozen"`
		Until  *time.Time `json:"until,omitempty"`
		Reason string     `json:"reason,omitempty"`
	} `json:"status"`
}

// PutDeployFreezeRequest is PUT .../deploy-freeze's body.
type PutDeployFreezeRequest struct {
	Windows []FreezeWindowResource `json:"windows"`
}

// CertificateResource mirrors internal/api's certificateStatus
// (internal/api/certificates.go): one entry of GET /api/v1/certificates.
// Status is "healthy", "expiring_soon", or "expired".
type CertificateResource struct {
	Domain    string    `json:"domain"`
	SANs      []string  `json:"sans,omitempty"`
	Issuer    string    `json:"issuer,omitempty"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	Status    string    `json:"status"`
	// Renewal is "ok" or "stalled".
	Renewal string `json:"renewal"`
	// Apps is every app or static site owning Domain; see
	// certificateStatus.Apps's own doc comment.
	Apps []string `json:"apps,omitempty"`
	// Source is "acme", "custom" or "proxy"; see certificateStatus.Source.
	Source string `json:"source"`
	// TLSOwner is who terminates TLS: acme, internal, proxy or custom.
	TLSOwner string `json:"tls_owner,omitempty"`
	// ACMEFailure is the CA's last error for this domain, when it has one.
	ACMEFailure *ACMEFailure `json:"acme_failure,omitempty"`
	// ExpiryClass is "incident" when this certificate's expiry needs an
	// operator, empty otherwise.
	ExpiryClass string `json:"expiry_class,omitempty"`
	// Kind is who signed it: internal, staging, letsencrypt, custom, proxy or other.
	Kind     string `json:"kind,omitempty"`
	DaysLeft int    `json:"days_left"`
	// LastRenewal is the last issue or renewal attempt.
	LastRenewal *CertRenewal `json:"last_renewal,omitempty"`
	NextRetryAt *time.Time   `json:"next_retry_at,omitempty"`
	// OCSPStatus is good, revoked, unknown, no_staple, stale or no_responder.
	OCSPStatus     string     `json:"ocsp_status,omitempty"`
	OCSPThisUpdate *time.Time `json:"ocsp_this_update,omitempty"`
	OCSPNextUpdate *time.Time `json:"ocsp_next_update,omitempty"`
	OCSPFetchedAt  *time.Time `json:"ocsp_fetched_at,omitempty"`
}

// RenewCertificateResource mirrors internal/api's
// renewCertificateResponse (internal/api/domain_tls_cert.go): POST
// .../cert/renew's response body.
type RenewCertificateResource struct {
	Domain               string `json:"domain"`
	HadStoredCertificate bool   `json:"had_stored_certificate"`
	Status               string `json:"status"`
	DroppedFallback      bool   `json:"dropped_fallback,omitempty"`
	Reason               string `json:"reason,omitempty"`
	PreviousError        string `json:"previous_error,omitempty"`
	Explanation          string `json:"explanation,omitempty"`
}

// OAuthProviderSettingsResource mirrors internal/api's
// oauthProviderSettingsResource (internal/api/oauth_settings.go):
// GET/PUT /api/v1/settings/oauth[/{provider}]'s wire shape. ClientSecret
// is never included in a response, only HasClientSecret.
type OAuthProviderSettingsResource struct {
	Provider           string `json:"provider"`
	Enabled            bool   `json:"enabled"`
	ClientID           string `json:"client_id,omitempty"`
	AllowedEmailDomain string `json:"allowed_email_domain,omitempty"`
	IssuerURL          string `json:"issuer_url,omitempty"`
	DisplayName        string `json:"display_name,omitempty"`
	TenantID           string `json:"tenant_id,omitempty"`
	HasClientSecret    bool   `json:"has_client_secret"`
}

// UpdateOAuthProviderSettingsRequest mirrors internal/api's
// updateOAuthProviderSettingsRequest: PUT
// /api/v1/settings/oauth/{provider}'s request body. An empty
// ClientSecret leaves the currently stored secret unchanged.
type UpdateOAuthProviderSettingsRequest struct {
	Enabled            bool   `json:"enabled"`
	ClientID           string `json:"client_id"`
	ClientSecret       string `json:"client_secret,omitempty"`
	AllowedEmailDomain string `json:"allowed_email_domain"`
	IssuerURL          string `json:"issuer_url"`
	DisplayName        string `json:"display_name"`
	TenantID           string `json:"tenant_id"`
}

// EmailSettingsResource mirrors internal/api's emailSettingsResource
// (internal/api/email_settings.go): the shape of both GET and PUT
// /api/v1/settings/email. Credential fields are write-only; the
// corresponding *Set booleans report presence instead.
type EmailSettingsResource struct {
	Backend string `json:"backend"`

	FromName       string `json:"from_name,omitempty"`
	FromAddress    string `json:"from_address,omitempty"`
	ReplyTo        string `json:"reply_to,omitempty"`
	EnvelopeFrom   string `json:"envelope_from,omitempty"`
	SendsPerMinute int    `json:"sends_per_minute,omitempty"`
	SendsPerDay    int    `json:"sends_per_day,omitempty"`
	TLSMode        string `json:"tls_mode,omitempty"`
	TLSSkipVerify  bool   `json:"tls_skip_verify,omitempty"`

	SMTPHost        string `json:"smtp_host,omitempty"`
	SMTPPort        int    `json:"smtp_port,omitempty"`
	SMTPUsername    string `json:"smtp_username,omitempty"`
	SMTPFrom        string `json:"smtp_from,omitempty"`
	SMTPPassword    string `json:"smtp_password,omitempty"`
	SMTPPasswordSet bool   `json:"smtp_password_set,omitempty"`

	SESRegion             string `json:"ses_region,omitempty"`
	SESAccessKeyID        string `json:"ses_access_key_id,omitempty"`
	SESFrom               string `json:"ses_from,omitempty"`
	SESSecretAccessKey    string `json:"ses_secret_access_key,omitempty"`
	SESSecretAccessKeySet bool   `json:"ses_secret_access_key_set,omitempty"`

	SESSMTPPort        int    `json:"ses_smtp_port,omitempty"`
	SESSMTPUsername    string `json:"ses_smtp_username,omitempty"`
	SESSMTPPassword    string `json:"ses_smtp_password,omitempty"`
	SESSMTPPasswordSet bool   `json:"ses_smtp_password_set,omitempty"`

	ResendFrom      string `json:"resend_from,omitempty"`
	ResendAPIKey    string `json:"resend_api_key,omitempty"`
	ResendAPIKeySet bool   `json:"resend_api_key_set,omitempty"`

	PostmarkServerToken    string `json:"postmark_server_token,omitempty"`
	PostmarkServerTokenSet bool   `json:"postmark_server_token_set,omitempty"`
	SendGridAPIKey         string `json:"sendgrid_api_key,omitempty"`
	SendGridAPIKeySet      bool   `json:"sendgrid_api_key_set,omitempty"`
	MailgunAPIKey          string `json:"mailgun_api_key,omitempty"`
	MailgunAPIKeySet       bool   `json:"mailgun_api_key_set,omitempty"`
	MailgunDomain          string `json:"mailgun_domain,omitempty"`
	MailgunRegion          string `json:"mailgun_region,omitempty"`

	SESRegions []string `json:"ses_regions,omitempty"`
}

// IngressSettingsResource mirrors internal/api's ingressSettingsResource
// (internal/api/ingress_settings.go): the shape of both GET and PUT
// /api/v1/settings/ingress. Writable fields have no omitempty so an empty value clears them.
type IngressSettingsResource struct {
	PrimaryDomain    string `json:"primary_domain"`
	ACMEEnabled      bool   `json:"acme_enabled"`
	ACMEEmail        string `json:"acme_email"`
	ACMEDirectoryURL string `json:"acme_directory_url"`
	HSTSEnabled      bool   `json:"hsts_enabled"`
	// FallbackDomainsEnabled toggles the automatic <app>.<dashed-ip>.sslip.io hostnames.
	FallbackDomainsEnabled bool `json:"fallback_domains_enabled"`
	// PublicHost and PublicHostSource are read-only (env, detected, disabled, none).
	PublicHost       string `json:"public_host,omitempty"`
	PublicHostSource string `json:"public_host_source,omitempty"`
	// PublicHTTPSPort is the port clients use behind a proxy; 0 means the ingress listen port.
	PublicHTTPSPort int `json:"public_https_port"`
	// TLSTerminatedUpstream: a proxy owns TLS, ACME is never attempted here.
	TLSTerminatedUpstream bool `json:"tls_terminated_upstream"`
	// IngressHTTPSPort is read-only, the port this server's ingress listens on.
	IngressHTTPSPort int `json:"ingress_https_port,omitempty"`
	// ACMESkippedUpstream and TrustedProxiesMissing are read-only.
	ACMESkippedUpstream   bool `json:"acme_skipped_upstream,omitempty"`
	TrustedProxiesMissing bool `json:"trusted_proxies_missing,omitempty"`
	// AppsBaseDomain gives new apps without a domain <app>.<base> and creates
	// the DNS record; the DNS fields tune the records Levelrail creates.
	AppsBaseDomain string `json:"apps_base_domain"`
	DNSCNAMETarget string `json:"dns_cname_target"`
	DNSTTLSeconds  int    `json:"dns_ttl_seconds"`
	DNSProxied     bool   `json:"dns_proxied"`
}

// HTTPSStatusResource mirrors internal/api's httpsStatusResource (GET/POST
// /api/v1/settings/ingress/https): state is off, pending, issued or failed.
type HTTPSStatusResource struct {
	State            string     `json:"state"`
	Domain           string     `json:"domain,omitempty"`
	PublicHost       string     `json:"public_host,omitempty"`
	PublicHostSource string     `json:"public_host_source,omitempty"`
	SuggestedDomain  string     `json:"suggested_domain,omitempty"`
	Staging          bool       `json:"staging"`
	Issuer           string     `json:"issuer,omitempty"`
	NotAfter         *time.Time `json:"not_after,omitempty"`
	Error            string     `json:"error,omitempty"`
	Hint             string     `json:"hint,omitempty"`
	DashboardURL     string     `json:"dashboard_url,omitempty"`
	DefaultEmail     string     `json:"default_email,omitempty"`
	Notice           string     `json:"notice,omitempty"`
	// Preflight is set on the enable response, or by GET ?preflight=true.
	Preflight []HTTPSPreflightPort `json:"preflight,omitempty"`
	DNSOK     *bool                `json:"dns_ok,omitempty"`
}

// HTTPSPreflightPort is one self-dial result; false is a hint, not proof.
type HTTPSPreflightPort struct {
	Port      int  `json:"port"`
	Reachable bool `json:"reachable"`
}

// EnableHTTPSRequest is POST /api/v1/settings/ingress/https's body.
type EnableHTTPSRequest struct {
	Email   string `json:"email,omitempty"`
	Staging bool   `json:"staging"`
}

// DashboardURLResource mirrors internal/api's dashboardURLResource (GET/PUT /api/v1/settings/dashboard-url).
type DashboardURLResource struct {
	DashboardURL string `json:"dashboard_url"`
	EffectiveURL string `json:"effective_url,omitempty"`
}

// DeployURLCopiesResource mirrors internal/api's deployURLCopiesResource
// (GET/PUT /api/v1/settings/deploy-url-copies). Source is stored, env or default.
type DeployURLCopiesResource struct {
	Mode    string   `json:"mode"`
	Source  string   `json:"source"`
	Default string   `json:"default"`
	Modes   []string `json:"modes"`
}

// AccountSSHKey mirrors internal/store's AccountSSHKey (GET/POST /api/v1/settings/ssh-keys); public half only.
type AccountSSHKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	PublicKey   string `json:"public_key"`
	KeyType     string `json:"key_type"`
	Fingerprint string `json:"fingerprint"`
	CreatedAt   string `json:"created_at"`
	CreatedBy   string `json:"created_by,omitempty"`
}

// BrandOverrides mirrors internal/brand's Overrides, the editable brand fields. Empty means inherit the brand file.
type BrandOverrides struct {
	Name             string `json:"name"`
	PrimaryColor     string `json:"primary_color"`
	PrimaryColorDark string `json:"primary_color_dark"`
	LogoSVG          string `json:"logo_svg"`
	SupportURL       string `json:"support_url"`
	SupportEmail     string `json:"support_email"`
	DocsURL          string `json:"docs_url"`
	DiscussionsURL   string `json:"discussions_url"`
}

// BrandSettingsResource mirrors internal/api's brandSettingsResource (GET/PUT /api/v1/settings/brand).
type BrandSettingsResource struct {
	Overrides BrandOverrides `json:"overrides"`
	Base      BrandOverrides `json:"base"`
	Effective BrandOverrides `json:"effective"`
}

// UpdateSettingsResource mirrors internal/api's updateSettingsResource
// (GET/PUT /api/v1/updates/settings): which release channel to compare
// against and whether to check for it in the background.
type UpdateSettingsResource struct {
	Channel           string   `json:"channel"`
	AutoUpdateEnabled bool     `json:"auto_update_enabled"`
	OfferedChannels   []string `json:"offered_channels,omitempty"`
}

// SetupStatusResource mirrors GET /api/v1/auth/setup-status.
type SetupStatusResource struct {
	NeedsSetup bool `json:"needs_setup"`
}

// AIAssistantSettingsResource mirrors internal/api's
// aiAssistantSettingsResource (internal/api/ai_settings.go): the shape
// of GET/PUT /api/v1/settings/ai-assistant. Keys never round-trip.
type AIAssistantSettingsResource struct {
	Configured     bool         `json:"configured"`
	Active         *AIModelRef  `json:"active,omitempty"`
	Fallback       []AIModelRef `json:"fallback"`
	Limits         AILimits     `json:"limits"`
	TokenUsageMont *int64       `json:"token_usage_month,omitempty"`
}

// AIModelRef names one provider and model pair.
type AIModelRef struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// AILimits mirrors the limits object of GET /api/v1/settings/ai-assistant.
type AILimits struct {
	MaxSteps           int   `json:"max_steps"`
	MonthlyTokenBudget int64 `json:"monthly_token_budget,omitempty"`
}

// AIChoiceRequest is PUT /api/v1/settings/ai-assistant's multi-provider body.
type AIChoiceRequest struct {
	Active   *AIModelRef   `json:"active,omitempty"`
	Fallback *[]AIModelRef `json:"fallback,omitempty"`
}

// AIProviderResource mirrors one entry of GET .../ai-assistant/providers.
type AIProviderResource struct {
	ID              string `json:"id"`
	Label           string `json:"label"`
	Kind            string `json:"kind"`
	DefaultBaseURL  string `json:"default_base_url"`
	BaseURLEditable bool   `json:"base_url_editable"`
	KeyURL          string `json:"key_url"`
	DefaultModel    string `json:"default_model"`
	Brand           string `json:"brand"`
	HasKey          bool   `json:"has_key"`
	BaseURL         string `json:"base_url,omitempty"`
	Status          string `json:"status"`
	StatusDetail    string `json:"status_detail,omitempty"`
	LastCheckedAt   string `json:"last_checked_at,omitempty"`
}

// SetAIProviderRequest is PUT .../providers/{id}'s body; empty fields are unchanged.
type SetAIProviderRequest struct {
	APIKey       string `json:"api_key,omitempty"`
	BaseURL      string `json:"base_url,omitempty"`
	DefaultModel string `json:"default_model,omitempty"`
}

// AIProviderTestResource is POST .../providers/{id}/test's response.
type AIProviderTestResource struct {
	OK           bool   `json:"ok"`
	Status       string `json:"status"`
	StatusDetail string `json:"status_detail,omitempty"`
	LatencyMS    int64  `json:"latency_ms"`
}

// AIModelResource is one entry of GET .../providers/{id}/models.
type AIModelResource struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	ContextWindow int    `json:"context_window,omitempty"`
	SupportsTools *bool  `json:"supports_tools,omitempty"`
}

// AIUsageDayResource is one (date, provider, model) row of GET /api/v1/ai/usage.
type AIUsageDayResource struct {
	Date             string `json:"date"`
	Provider         string `json:"provider"`
	Model            string `json:"model"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	Requests         int64  `json:"requests"`
	Errors           int64  `json:"errors"`
}

// AIUsageResource is GET /api/v1/ai/usage's response.
type AIUsageResource struct {
	Days   []AIUsageDayResource `json:"days"`
	Totals struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
		Requests         int64 `json:"requests"`
		Errors           int64 `json:"errors"`
	} `json:"totals"`
}

// AIChatSessionCreatedResource mirrors internal/api's
// aiChatSessionCreatedResource: POST /api/v1/ai/sessions's response.
type AIChatSessionCreatedResource struct {
	ID string `json:"id"`
}

// AIChatSessionSummaryResource mirrors internal/api's
// aiChatSessionSummaryResource: one row of GET /api/v1/ai/sessions's
// list response, no message content.
type AIChatSessionSummaryResource struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AIChatToolCallResource mirrors store.AIChatToolCall's JSON shape, as
// carried on an AIChatMessageResource.
type AIChatToolCallResource struct {
	ID             string          `json:"id"`
	ConfirmationID string          `json:"confirmation_id,omitempty"`
	Name           string          `json:"name"`
	Arguments      json.RawMessage `json:"arguments"`
	ReadOnly       bool            `json:"read_only"`
	Status         string          `json:"status"`
	Result         json.RawMessage `json:"result,omitempty"`
	IsError        bool            `json:"is_error,omitempty"`
	ActingAs       string          `json:"acting_as,omitempty"`
	Abilities      []string        `json:"abilities,omitempty"`
}

// AIChatMessageResource mirrors internal/api's aiChatMessageResource.
type AIChatMessageResource struct {
	ID        string                   `json:"id"`
	Role      string                   `json:"role"`
	Content   string                   `json:"content"`
	ToolCalls []AIChatToolCallResource `json:"tool_calls"`
	CreatedAt time.Time                `json:"created_at"`
}

// AIChatSessionResource mirrors internal/api's aiChatSessionResource:
// GET /api/v1/ai/sessions/{id}'s response, the full transcript.
type AIChatSessionResource struct {
	ID       string                  `json:"id"`
	Messages []AIChatMessageResource `json:"messages"`
}

// AIChatSSEEvent mirrors every shape internal/api/ai_chat.go's
// aiSSESink can write on the bare "data: <json>\n\n" line
// POST /api/v1/ai/sessions/{id}/messages and
// POST .../confirmations/{id} stream: Type discriminates which of the
// other fields are populated (text_delta -> Text, tool_call_proposed ->
// ConfirmationID/ToolUseID/Name/Arguments, tool_result ->
// ToolUseID/Name/Result/IsError, done -> no other field).
type AIChatSSEEvent struct {
	Type           string          `json:"type"`
	Text           string          `json:"text,omitempty"`
	ConfirmationID string          `json:"confirmation_id,omitempty"`
	ToolUseID      string          `json:"tool_use_id,omitempty"`
	Name           string          `json:"name,omitempty"`
	Arguments      json.RawMessage `json:"arguments,omitempty"`
	ReadOnly       bool            `json:"read_only,omitempty"`
	Result         json.RawMessage `json:"result,omitempty"`
	IsError        bool            `json:"is_error,omitempty"`
	ActingAs       string          `json:"acting_as,omitempty"`
	Abilities      []string        `json:"abilities,omitempty"`
}

// CreateAIChatMessageRequest mirrors internal/api's
// createAIChatMessageRequest: POST
// /api/v1/ai/sessions/{id}/messages's request body.
type CreateAIChatMessageRequest struct {
	Content string `json:"content"`
}

// ResolveAIChatConfirmationRequest mirrors internal/api's
// resolveAIChatConfirmationRequest: POST
// /api/v1/ai/sessions/{id}/confirmations/{confirmation_id}'s request body.
type ResolveAIChatConfirmationRequest struct {
	Approve bool `json:"approve"`
}

// AppStorageResource mirrors internal/api's appStorageResource
// (internal/api/apps_storage.go): PUT/DELETE
// /api/v1/apps/{name}/storage's response.
type AppStorageResource struct {
	AppName         string `json:"app_name"`
	StorageTargetID string `json:"storage_target_id,omitempty"`
}

// SetAppStorageRequest mirrors internal/api's setAppStorageRequest:
// PUT /api/v1/apps/{name}/storage's request body.
type SetAppStorageRequest struct {
	StorageTargetID string `json:"storage_target_id"`
}

// GitHubAppRepoResource mirrors internal/api's gitHubAppRepoResource:
// one entry of GET /api/v1/github-app/repos.
type GitHubAppRepoResource struct {
	FullName      string `json:"full_name"`
	Name          string `json:"name"`
	OwnerLogin    string `json:"owner_login"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
	CloneURL      string `json:"clone_url"`
	// AccountType is "user" or "organization" (migrations/0282): which
	// connected installation this repo came from.
	AccountType string `json:"account_type"`
}

// GitHubAppRepoListResource mirrors internal/api's
// gitHubAppRepoListResource: GET /api/v1/github-app/repos's response,
// repos from every connected installation plus one error per
// installation that failed to list.
type GitHubAppRepoListResource struct {
	Repos  []GitHubAppRepoResource        `json:"repos"`
	Errors []GitHubAppRepoListErrResource `json:"errors,omitempty"`
}

// GitHubAppRepoListErrResource is one entry of
// GitHubAppRepoListResource.Errors.
type GitHubAppRepoListErrResource struct {
	AccountLogin string `json:"account_login"`
	Error        string `json:"error"`
}

// GitHubAppInstallationResource mirrors internal/api's
// gitHubAppInstallationResource: one entry of
// GET /api/v1/github-app/installations.
type GitHubAppInstallationResource struct {
	ID             int64  `json:"id"`
	InstallationID int64  `json:"installation_id"`
	AccountLogin   string `json:"account_login"`
	AccountType    string `json:"account_type"`
	ConnectedAt    string `json:"connected_at"`
}

// GitHubAppInstallationListResource mirrors internal/api's
// gitHubAppInstallationListResource: GET
// /api/v1/github-app/installations's response. AddOrgURL is empty when
// the connection predates migrations/0282's slug column and hasn't been
// re-registered since.
type GitHubAppInstallationListResource struct {
	Installations []GitHubAppInstallationResource `json:"installations"`
	AddOrgURL     string                          `json:"add_org_url,omitempty"`
	AppPublic     *bool                           `json:"app_public,omitempty"`
	MakePublicURL string                          `json:"make_public_url,omitempty"`
}

// GitAppBranchResource mirrors the identical branch wire shape every git
// provider App integration returns: internal/api's gitHubAppBranchResource,
// gitLabAppBranchResource, and bitbucketAppBranchResource are structurally
// the same two fields, so this client uses one type for all three.
type GitAppBranchResource struct {
	Name      string `json:"name"`
	CommitSHA string `json:"commit_sha"`
}

// UseRepoAsSourceRequest mirrors internal/api's useRepoAsSourceRequest:
// the request body every provider's own use-as-source route shares
// (github-app, gitlab-app, bitbucket-app).
type UseRepoAsSourceRequest struct {
	AppName string `json:"app_name"`
	// Repo names the repository on a provider connection: a project id for GitLab, owner/name otherwise.
	Repo        string `json:"repo,omitempty"`
	Branch      string `json:"branch,omitempty"`
	BuildType   string `json:"build_type,omitempty"`
	BuildPath   string `json:"build_path,omitempty"`
	TriggerMode string `json:"trigger_mode,omitempty"`
}

// UseGitHubRepoAsSourceResponse mirrors internal/api's
// useGitHubRepoAsSourceResponse: GitSourceResource plus whether the push
// webhook was actually auto-registered.
type UseGitHubRepoAsSourceResponse struct {
	GitSourceResource
	WebhookRegistered bool   `json:"webhook_registered"`
	WebhookError      string `json:"webhook_error,omitempty"`
}

// GitProviderResource mirrors internal/api's gitProviderResource: one
// entry of GET /api/v1/git-providers, a capability summary for one git
// provider (github, gitlab, bitbucket, gitea).
type GitProviderResource struct {
	Provider           string `json:"provider"`
	Connected          bool   `json:"connected"`
	CanListBranches    bool   `json:"can_list_branches"`
	CanRegisterWebhook bool   `json:"can_register_webhook"`
	CanAuthClone       bool   `json:"can_auth_clone"`
	// Connection is the last known health: ok, needs_reauthorize, revoked or rate_limited.
	Connection GitConnectionResource `json:"connection"`
	// Connections counts configured connections; Authorized counts those holding a token.
	Connections int `json:"connections"`
	Authorized  int `json:"authorized"`
}

// GitConnectionResource mirrors internal/api's gitConnResource.
type GitConnectionResource struct {
	Status      string     `json:"status"`
	Detail      string     `json:"detail,omitempty"`
	NextCheckAt *time.Time `json:"next_check_at,omitempty"`
}

// GitHubAppStatusResource mirrors internal/api's gitHubAppStatusResource:
// GET /api/v1/github-app's response. No secret fields ever appear here.
type GitHubAppStatusResource struct {
	Connected          bool   `json:"connected"`
	AppID              int64  `json:"app_id,omitempty"`
	ClientID           string `json:"client_id,omitempty"`
	InstanceURL        string `json:"instance_url,omitempty"`
	Installed          bool   `json:"installed"`
	InstallationStatus string `json:"installation_status,omitempty"`
	AccountLogin       string `json:"account_login,omitempty"`
	CreatedAt          string `json:"created_at,omitempty"`
	BaseURL            string `json:"base_url,omitempty"`
	WebhookURL         string `json:"webhook_url,omitempty"`
	WebhookReady       bool   `json:"webhook_ready"`
}

// StaticSiteResource mirrors internal/api's staticSiteResource
// (internal/api/static_sites.go): one entry of GET /api/v1/static-sites.
type StaticSiteResource struct {
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
}

// apiErrorBody is the JSON shape every non-2xx response from the
// control plane returns (internal/api/respond.go's own apiError).
type apiErrorBody struct {
	Error     string          `json:"error"`
	Code      string          `json:"code,omitempty"`
	Message   string          `json:"message,omitempty"`
	RequestID string          `json:"request_id,omitempty"`
	Fix       json.RawMessage `json:"fix,omitempty"`
	// MissingVariables lists unset required compose variables (names and messages only).
	MissingVariables []MissingVariable `json:"missing_variables,omitempty"`
	// Issues are the located document problems of a 422.
	Issues []iac.Issue `json:"issues,omitempty"`
	// Tags is what a partly applied tag change left on the resource.
	Tags []string `json:"tags,omitempty"`
	// Violations are the deploy policy rules that blocked a deploy.
	Violations []PolicyViolation `json:"violations,omitempty"`
	// ReasonCode and Next come with an agent refusal.
	ReasonCode string `json:"reason_code,omitempty"`
	Next       string `json:"next,omitempty"`
}

// codePolicyViolation is internal/policy.CodeViolation on the wire.
const codePolicyViolation = "policy_violation"

// policyViolations is empty for other bodies that use the same field name.
func (b apiErrorBody) policyViolations() []PolicyViolation {
	if b.Code != codePolicyViolation {
		return nil
	}
	return b.Violations
}

// codeInError marks the {error: code, message: text} shape, where message is the sentence to show.
func (b apiErrorBody) codeInError() bool {
	return b.Message != "" && b.Error != "" && !strings.ContainsAny(b.Error, " :")
}

// MissingVariable is one required compose variable with no value.
type MissingVariable struct {
	Name      string `json:"name"`
	Message   string `json:"message"`
	Multiline bool   `json:"multiline,omitempty"`
}

// fixText flattens the fix field, a plain string or an object with a label.
func (b apiErrorBody) fixText() string {
	var s string
	if json.Unmarshal(b.Fix, &s) == nil {
		return s
	}
	var o struct {
		Label string `json:"label"`
	}
	if json.Unmarshal(b.Fix, &o) == nil {
		return o.Label
	}
	return ""
}

// fixCommand is the CLI command of an object fix, empty for a string fix.
func (b apiErrorBody) fixCommand() string {
	var o struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(b.Fix, &o) != nil {
		return ""
	}
	return o.Command
}

// APIError is returned by Client methods for a non-2xx HTTP response: a
// real reply from the server, as opposed to a network-level failure
// (connection refused, DNS, timeout), which Client methods return as a
// plain wrapped error instead. Callers distinguish the two with
// errors.As, which is what picks the CLI's exit code and lets the MCP
// server surface a specific tool error (e.g. a 403's "token lacks the
// required ability" message) rather than a generic failure.
type APIError struct {
	StatusCode int
	Message    string
	// RetryAfter is parsed from the response's Retry-After header
	// (seconds form only, the only form this control plane ever sends),
	// 0 when absent. Currently only the general per-actor rate limiter
	// (429 Too Many Requests, internal/api/api_rate_limit.go) sets it,
	// but any future response carrying the header gets the same
	// treatment for free.
	RetryAfter time.Duration
	// Code is the machine-readable reason some refusals carry, such as
	// step_up_required or step_up_code_required.
	Code string
	// RequestID and Fix are the server's correlation id and suggested remedy, when sent.
	RequestID string
	Fix       string
	// FixCommand is the CLI command for Fix, written with the canonical program name.
	FixCommand string
	// ReasonCode and Next are set on an agent refusal: why, and the one thing to do about it.
	ReasonCode string
	Next       string
	// MissingVariables is set on a deploy refused for unset required variables.
	MissingVariables []MissingVariable
	// Issues are the located document problems of a 422, empty otherwise.
	Issues []iac.Issue
	// Tags is set on a partly applied tag change, holding the tags the resource has now.
	Tags []string
	// Violations is set on a deploy blocked by a deploy policy: every rule, not only the first.
	Violations []PolicyViolation
	// Firewall is set when the ingress firewall, not the API, refused the request.
	Firewall *FirewallBlock
}

// Error renders the server message, appending the next step and a retry hint when set.
func (e *APIError) Error() string {
	msg := fmt.Sprintf("server returned %d: %s", e.StatusCode, e.Message)
	if e.Next != "" {
		msg += fmt.Sprintf(" (reason: %s, next: %s)", e.ReasonCode, e.Next)
	}
	if e.RetryAfter > 0 {
		msg += fmt.Sprintf(" (retry after %s)", e.RetryAfter)
	}
	return msg
}

// AppStatusEntry is one row of GET /api/v1/apps reduced to its name and
// status rollup (internal/api's appStatusSummary).
type AppStatusEntry struct {
	Name   string `json:"name"`
	Status struct {
		Label   string `json:"label"`
		Variant string `json:"variant"`
		// Reason and Message name the first failing condition, empty when healthy.
		Reason  string `json:"reason,omitempty"`
		Message string `json:"message,omitempty"`
		// Cause, Fix and FixTarget are empty from servers that predate them.
		Cause     string `json:"cause,omitempty"`
		Fix       string `json:"fix,omitempty"`
		FixTarget string `json:"fix_target,omitempty"`
	} `json:"status"`
}

// NodeStatusEventResource mirrors internal/api's nodeStatusEventResource.
type NodeStatusEventResource struct {
	FromStatus string    `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	CreatedAt  time.Time `json:"created_at"`
}

// OrphanResource mirrors internal/orphans.Orphan: a leftover container or
// volume that desired state no longer accounts for.
type OrphanResource struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	ID        string `json:"id,omitempty"`
	NodeID    string `json:"node_id"`
	Reason    string `json:"reason"`
	Image     string `json:"image,omitempty"`
	SizeBytes int64  `json:"size_bytes,omitempty"`
	PlacedOn  string `json:"placed_on,omitempty"`
	Skip      string `json:"skip,omitempty"`
}

// OrphanFinding is an OrphanResource plus its grace period status.
type OrphanFinding struct {
	OrphanResource
	FirstSeenAt *string `json:"first_seen_at,omitempty"`
	ReapAfter   *string `json:"reap_after,omitempty"`
	Due         bool    `json:"due"`
}

// OrphanFailure is an orphan the reaper could not remove.
type OrphanFailure struct {
	OrphanResource
	Error string `json:"error"`
}

// OrphanReport mirrors internal/orphans.Report.
type OrphanReport struct {
	DryRun      bool             `json:"dry_run"`
	Findings    []OrphanFinding  `json:"findings"`
	Removed     []OrphanResource `json:"removed"`
	Failed      []OrphanFailure  `json:"failed,omitempty"`
	Unreachable []string         `json:"unreachable,omitempty"`
	Halted      string           `json:"halted,omitempty"`
}

// CascadeDeleteResult mirrors internal/api's cascadeResponse. The zero value
// is what a 204 (nothing inside) decodes to.
type CascadeDeleteResult struct {
	Status           string                 `json:"status"`
	DeletedApps      []string               `json:"deleted_apps"`
	DeletedDatabases []string               `json:"deleted_databases"`
	TeardownPending  []string               `json:"teardown_pending,omitempty"`
	Failed           []CascadeDeleteFailure `json:"failed,omitempty"`
}

// CascadeDeleteFailure is one member a cascading delete could not remove.
type CascadeDeleteFailure struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Error string `json:"error"`
}

// MajorUpgradeResource mirrors internal/api's majorUpgradeResource.
type MajorUpgradeResource struct {
	ID             string `json:"id"`
	DatabaseName   string `json:"database_name"`
	FromVersion    string `json:"from_version"`
	ToVersion      string `json:"to_version"`
	Status         string `json:"status"`
	Phase          string `json:"phase,omitempty"`
	SnapshotVolume string `json:"snapshot_volume,omitempty"`
	Error          string `json:"error,omitempty"`
	StartedAt      string `json:"started_at"`
	FinishedAt     string `json:"finished_at,omitempty"`
}

// SetNodeFailureDomainRequest is the body of PUT /api/v1/nodes/{id}/region. A nil
// field keeps the stored value; a pointer to "" clears it.
type SetNodeFailureDomainRequest struct {
	Region   *string `json:"region,omitempty"`
	Provider *string `json:"provider,omitempty"`
	Zone     *string `json:"zone,omitempty"`
}

// AppPreviewCard mirrors internal/api's previewCardResource: only the fields a script needs.
type AppPreviewCard struct {
	ImageURL string `json:"image_url,omitempty"`
	State    string `json:"state,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// TemplateCompatItem mirrors internal/api's templateCompatItem: one recorded
// install gap from GET /api/v1/templates/compat.
type TemplateCompatItem struct {
	TemplateID string `json:"template_id"`
	NodeArch   string `json:"node_arch"`
	Class      string `json:"class"`
	Detail     string `json:"detail,omitempty"`
	Failures   int    `json:"failures"`
	FirstSeen  string `json:"first_seen"`
	LastSeen   string `json:"last_seen"`
	Cause      string `json:"cause"`
	Fix        string `json:"fix"`
}

// BisectRelease mirrors one release in a deploy bisect.
type BisectRelease struct {
	DeployID  string    `json:"deploy_id"`
	Image     string    `json:"image"`
	CommitSHA string    `json:"commit_sha,omitempty"`
	StartedAt time.Time `json:"started_at"`
}

// DeployBisectResource mirrors GET /api/v1/apps/{name}/deploys/bisect's response.
type DeployBisectResource struct {
	LastGood  BisectRelease   `json:"last_good"`
	FirstBad  BisectRelease   `json:"first_bad"`
	Next      *BisectRelease  `json:"next,omitempty"`
	Culprit   *BisectRelease  `json:"culprit,omitempty"`
	Suspects  []BisectRelease `json:"suspects,omitempty"`
	Remaining int             `json:"remaining"`
	StepsLeft int             `json:"steps_left"`
}

// OplogGap is a span of MongoDB history that was never captured.
type OplogGap struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// OplogCaptureResource mirrors internal/api's oplogCaptureResource.
type OplogCaptureResource struct {
	Engine           string           `json:"engine"`
	Enabled          bool             `json:"enabled"`
	EnabledAt        string           `json:"enabled_at,omitempty"`
	TargetID         string           `json:"target_id,omitempty"`
	RetentionDays    int              `json:"retention_days,omitempty"`
	RestoreAvailable bool             `json:"restore_available"`
	CapturedStart    string           `json:"captured_start,omitempty"`
	CapturedEnd      string           `json:"captured_end,omitempty"`
	Gaps             []OplogGap       `json:"gaps,omitempty"`
	WindowError      string           `json:"window_error,omitempty"`
	Shipping         *WALShipResource `json:"shipping,omitempty"`
	Notice           string           `json:"notice,omitempty"`
}

// ProxyConfigRoute mirrors internal/api's proxyConfigRoute.
type ProxyConfigRoute struct {
	Domain    string `json:"domain"`
	App       string `json:"app"`
	NodeID    string `json:"node_id"`
	NodeName  string `json:"node_name,omitempty"`
	Upstream  string `json:"upstream"`
	TLSStatus string `json:"tls_status,omitempty"`
	TLSSource string `json:"tls_source,omitempty"`
	Snippet   string `json:"snippet"`
}

// ProxyConfigPort mirrors internal/api's proxyConfigPort.
type ProxyConfigPort struct {
	App           string `json:"app"`
	NodeID        string `json:"node_id"`
	NodeName      string `json:"node_name,omitempty"`
	Kind          string `json:"kind"`
	ContainerPort int    `json:"container_port"`
	HostPort      int    `json:"host_port"`
	Protocol      string `json:"protocol"`
	Bind          string `json:"bind"`
}

// ProxyConfigResource is GET /api/v1/network/proxy/config.
type ProxyConfigResource struct {
	Routes []ProxyConfigRoute `json:"routes"`
	Ports  []ProxyConfigPort  `json:"ports"`
}
