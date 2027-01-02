// Package application implements the declarative app spec's service
// contract and the application controller: the
// reconcile.Controller that converges a.
package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/integrations"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/secretrotation"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/vault"
	"github.com/glincker/levelrail/kit/netguard"
	"github.com/glincker/levelrail/kit/probe"
)

// ServiceStore is the narrow surface this controller needs from
// internal/store, so tests can fake it without a real database.
// *store.DB satisfies this.
type ServiceStore interface {
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	// ListAppStreamsForService returns every raw TCP stream
	// (migrations/0279_app_streams.sql) targeting this service, read
	// fresh on every container creation: createAndStart publishes one
	// extra container port per entry, alongside desired.Port.
	ListAppStreamsForService(ctx context.Context, serviceName string) ([]store.AppStream, error)
}

// SecretResolver is the narrow surface this controller needs from
// internal/secrets.Manager, so tests can fake it without
// a real master key or database. *secrets.Manager satisfies this
// structurally. Resolve's plaintext return value is used exactly once,
// merged into a container's env map immediately before
// docker.Runtime.Create, and never persisted anywhere by this
// controller.
type SecretResolver interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// StorageTargetStore is the narrow surface this controller needs to
// resolve store.DesiredService.StorageTargetID into a real bucket
// connection: just the one read, GetBackupTarget, the same "narrow
// interface at the boundary" shape ServiceStore/SecretResolver already
// establish. *store.DB satisfies this structurally, the same type that
// already backs internal/api's own BackupTargetStore for
// GET/POST/DELETE /api/v1/backup-targets.
type StorageTargetStore interface {
	GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error)
}

// RegistryCredentialStore is the narrow surface this controller needs to
// resolve store.DesiredService.RegistryCredentialID into a real
// username, the same "just the one read" shape StorageTargetStore
// establishes just above. *store.DB satisfies this structurally.
type RegistryCredentialStore interface {
	GetRegistryCredential(ctx context.Context, id string) (store.RegistryCredential, error)
	GetRegistryCredentialByHost(ctx context.Context, host string) (store.RegistryCredential, error)
}

// DatabaseAttachmentStore is the narrow surface this controller needs to
// resolve a { from: ... } env var (store.DesiredService.DatabaseEnv,
// store.DesiredService.DatabaseAttachment) against a real managed
// database: just the one read, the same shape StorageTargetStore/
// RegistryCredentialStore already establish. *store.DB satisfies this
// structurally.
type DatabaseAttachmentStore interface {
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
}

// VaultSettingsStore is the narrow surface this controller needs to
// resolve a { vault: ... } env var (store.DesiredService.VaultEnv)
// against the platform's own Vault connection config: just the one
// read, the same shape StorageTargetStore/DatabaseAttachmentStore
// already establish. *store.DB satisfies this structurally.
type VaultSettingsStore interface {
	GetVaultSettings(ctx context.Context) (store.VaultSettings, error)
}

// VaultResolver is the narrow surface this controller needs from
// internal/vault.Resolver: a live read against an external Vault
// instance, never persisted anywhere by this controller, the same
// discipline SecretResolver.Resolve already holds for envelope-encrypted
// values.
type VaultResolver interface {
	Resolve(ctx context.Context, cfg store.VaultSettings, credential, path, key string) (string, error)
}

// SecretSources resolves secret://conn/path#key references through named
// connections. Kept free of the resolver package to keep its fan-in small.
type SecretSources interface {
	ResolveRef(ctx context.Context, conn, path, key string, version int) (string, error)
}

// SecretRefGuard is an optional SecretSources capability: it vets a reference against the
// connection's allow lists for the service's environment before any read. An error blocks the container.
type SecretRefGuard interface {
	CheckRef(ctx context.Context, envID, conn, path string) error
	// CheckUnvettedRef is the stricter check for a reference no gated write vetted: only a
	// connection that delegates this environment and path may serve it.
	CheckUnvettedRef(ctx context.Context, envID, conn, path string) error
}

// ProjectEnvStore is the narrow surface this controller needs to
// resolve store.DesiredService.ProjectID into that project's shared env
// vars (resolveEnv's own doc comment on precedence). *store.DB satisfies
// this structurally, the same type that already backs internal/api's
// own project env endpoints.
type ProjectEnvStore interface {
	ListProjectEnvVars(ctx context.Context, projectID string) (map[string]string, error)
}

// OrganizationEnvStore is the narrow surface this controller needs to
// resolve store.DesiredService.ProjectID's organization's shared env
// vars, one tier below ProjectEnvStore (resolveEnv's own doc comment on
// precedence). *store.DB satisfies this structurally: its
// ListOrganizationEnvVarsForProject hides the projects.org_id join so
// this package never needs to know a project carries one.
type OrganizationEnvStore interface {
	ListOrganizationEnvVarsForProject(ctx context.Context, projectID string) (map[string]string, error)
}

// EnvironmentEnvLister is the narrow surface this controller needs to
// resolve store.DesiredService.EnvironmentID's shared env vars, the tier
// between ProjectEnvStore and this service's own Env (resolveEnv's own
// doc comment on precedence). Unlike OrganizationEnvStore, no join is
// needed: EnvironmentID already lives directly on DesiredService.
// *store.DB satisfies this structurally.
type EnvironmentEnvLister interface {
	ListEnvironmentEnvVars(ctx context.Context, environmentID string) (map[string]string, error)
}

// AppIntegrationStore is the narrow surface this controller needs to
// resolve this service's attached internal/integrations catalog entries
// (resolveIntegrationEnv) into env vars, one list read. *store.DB
// satisfies this structurally.
type AppIntegrationStore interface {
	ListAppIntegrationsForService(ctx context.Context, serviceName string) ([]store.AppIntegration, error)
}

// DeployRecorder is the narrow surface this controller needs to record
// the deploy-frequency metric. *telemetry.DB satisfies this
// structurally; not imported directly, same reasoning ServiceStore/
// SecretResolver above already establish. RecordDeploy is only ever
// called on a real deploy cutover (justDeployed below, the "Deployed"
// reason), never on a reconcile tick that finds nothing to do, so a
// series of recorded samples over time IS deploy frequency, no separate
// rate computation needed downstream.
type DeployRecorder interface {
	RecordDeploy(ctx context.Context, serviceName string, at time.Time) error
}

// HookRunRecorder is the narrow surface this controller needs to persist
// a pre/post-deploy hook's outcome (store.ServiceHooks,
// migrations/0083_service_hook_runs.sql), so GET
// /api/v1/apps/{name}/hook-runs has something to show. *store.DB
// satisfies this structurally. nil is valid: a hook still executes and
// still gates the deploy exactly the same way, its outcome (this pass)
// is just never persisted for later viewing, the same "optional
// persistence, mandatory behavior" split DeployRecorder above already
// makes for the deploy-frequency metric.
type HookRunRecorder interface {
	UpsertHookRun(ctx context.Context, run store.HookRun) error
}

const defaultReadyBudget = 60 * time.Second

// defaultHookTimeout bounds how long a single pre/post-deploy hook
// command may run before this controller gives up on it and treats it as
// a failure. Considerably longer than defaultReadyBudget: a database
// migration is exactly the kind of command an operator would put here,
// and those can legitimately take minutes on a large table, unlike an
// HTTP readiness probe.
const defaultHookTimeout = 5 * time.Minute

// reasonInitFailed is the reconcile reason when an init container fails.
const reasonInitFailed = "InitContainerFailed"

// reasonSidecarFailed is the reconcile reason when a sidecar container does not start.
const reasonSidecarFailed = "SidecarFailed"

// hookOutputCap bounds how much of a hook command's output this
// controller holds in memory and persists via HookRunRecorder, the same
// "an unbounded buffer fed by a command this package doesn't control is
// not acceptable" reasoning internal/api's own exec endpoint
// (cappedWriter, internal/api/exec.go) already applies to the identical
// docker.Runtime.Exec stream.
const hookOutputCap = 64 * 1024

// Deploy strategies this controller actually implements. Values match
// internal/spec's StrategyRolling/StrategyRecreate/StrategyBlueGreen
// exactly, kept as this package's own unexported constants rather than
// importing internal/spec, the same "define locally, don't import a
// higher-level package's vocabulary" convention store.DesiredService's
// own Strategy field doc comment already establishes.
const (
	strategyRolling   = "rolling"
	strategyRecreate  = "recreate"
	strategyBlueGreen = "blue-green"
)

// Controller converges one named service's desired state (read fresh
// from ServiceStore on every Reconcile, never cached) to a running
// container.
type Controller struct {
	serviceName string
	conditions  ConditionReader
	store       ServiceStore
	// reservedOwnerEventAt coalesces the stored reserved-name refusal event.
	reservedOwnerEventAt atomic.Int64
	// databaseRefEventAt coalesces the stored database reference refusal event.
	databaseRefEventAt atomic.Int64
	// legacyVaultEventAt coalesces the stored legacy vault path refusal event.
	legacyVaultEventAt atomic.Int64
	heal               selfHealState
	runtime            docker.Runtime
	shares             ShareMounter  // nil is valid: no network shares are mounted
	snap               *PassSnapshot // nil is valid: every listing goes to the runtime, see WithPassSnapshot
	snapNode           string
	imageIDs           *ImageIDCache // nil is valid: every check asks the runtime, see WithImageIDCache
	imageNode          string
	httpClient         *http.Client
	// probeUnreachableLogged keeps an unreachable-node warning to one per outage.
	probeUnreachableLogged atomic.Bool
	probeLimits            probe.Limits
	readyBudget            time.Duration
	readyBudgetPinned      bool                         // WithReadyBudget was given, so the runtime default does not override it
	healthDefaults         func() HealthDefaults        // nil keeps the built-in probe defaults
	completionBudget       time.Duration                // 0 reads EnvOneShotTimeout, see effectiveCompletionBudget
	secretResolver         SecretResolver               // nil is valid: a service with no secret-backed env vars never needs one
	deployRecorder         DeployRecorder               // nil is valid: deploy frequency just isn't recorded
	meshDNSAddr            string                       // empty is valid: no mesh DNS server is running, or it hasn't resolved a container-reachable address, see WithMeshDNSAddr
	meshDNSFn              func(nodeID string) []string // nil falls back to meshDNSAddr, see WithMeshDNSFunc
	meshDB                 *MeshDatabaseConfig
	meshZone               string                      // empty is valid: resolveDatabaseField falls back to the database's container name, see WithMeshZone
	localNodeID            string                      // empty falls back to meshDB.LocalNodeID, see WithLocalNodeID
	mountNote              string                      // set per pass when requireMount was skipped on a remote node
	mountCheck             func(hostPath string) error // nil falls back to bindmount.CheckMounted, see WithMountCheck
	nodeGPU                NodeGPUChecker              // nil is valid: no GPU placement check, see WithNodeGPU
	storageTargets         StorageTargetStore          // nil is valid: a service with no StorageTargetID never needs one, see WithStorageTargets
	projectEnv             ProjectEnvStore             // nil is valid: project vars are just skipped, see WithProjectEnv
	orgEnv                 OrganizationEnvStore        // nil is valid: organization vars are just skipped, see WithOrganizationEnv
	environmentEnv         EnvironmentEnvLister        // nil is valid: environment vars are just skipped, see WithEnvironmentEnv
	appIntegrations        AppIntegrationStore         // nil is valid: attached-integration env vars are just skipped, see WithAppIntegrations
	bucketBindings         BucketBindingStore          // nil is valid: bound buckets are just skipped, see WithBucketBindings
	gateway                ObjectGateway               // built-in object storage
	modelAttachments       ModelAttachmentStore        // nil is valid: attached models are just skipped
	appEmailEnv            AppEmailEnv                 // nil is valid: no SMTP_* env is injected
	systemEnv              SystemEnvSource             // zero is valid: no LEVELRAIL_* env is set, see WithSystemEnv
	brokerSrc              BrokerSource                // nil is valid: no credential broker, see WithCredentialBroker
	brokerSettings         BrokerSettings
	imageFallbacks         func(ctx context.Context) []string // nil is valid: no registry fallbacks, see WithImageMirrorFallbacks
	brokerMemMiB           func(ctx context.Context) int
	broker                 *brokerState
	modelBaseURL           func(store.Model) string
	networkPrefix          string // empty falls back to defaultNetworkPrefix, see WithNetworkPrefix
	pullTokens             func(image string) (string, bool, error)
	pullTokenActive        func() bool
	registryCreds          RegistryCredentialStore // nil is valid: a service with no RegistryCredentialID never needs one, see WithRegistryCredentials
	matchCredentialByHost  func(context.Context) bool
	databaseScope          DatabaseScopeStore      // nil is valid: every referenced database is attached, see WithDatabaseScope
	databases              DatabaseAttachmentStore // nil is valid: a service with no DatabaseEnv/DatabaseAttachment never needs one, see WithDatabaseAttachments
	vaultSettings          VaultSettingsStore      // nil is valid: a service with no VaultEnv never needs one, see WithVaultSettings
	legacyVaultPrefixes    func(context.Context) []string
	secretSources          func() SecretSources                                         // late bound: the connection service is built after the controllers' options
	lostImages             func() LostImageHandler                                      // late bound like secretSources; nil keeps the plain pull path
	vaultResolver          VaultResolver                                                // nil is valid: a service with no VaultEnv never needs one, see WithVaultResolver
	hookRuns               HookRunRecorder                                              // nil is valid: a hook run's outcome just isn't persisted, see WithHookRunRecorder
	napStore               NapStore                                                     // nil is valid: suspended apps are always removed
	napReclaim             func(ctx context.Context, app string, containerIDs []string) // nil keeps a nap's memory resident
	napEnvRetry            func(ctx context.Context) time.Duration                      // nil uses defaultNapEnvRetry
	traceStore             TraceStore                                                   // nil is valid: no deploy trace is written, see WithTraceStore
	probeAttempts          ProbeAttemptRecorder                                         // nil is valid: individual probe attempts just aren't persisted, see WithProbeAttemptRecorder
	preDeployCheck         func(ctx context.Context, command string) (string, error)    // nil runs every hook unchecked
	autoHost               func(ctx context.Context, app string) (string, bool)         // nil leaves app refs without a generated host
	initTimeout            func(ctx context.Context) time.Duration                      // nil uses hookTimeout
	hookTimeoutSource      func(ctx context.Context) time.Duration                      // nil or zero uses hookTimeout, see WithHookTimeoutSource
	hookTimeout            time.Duration                                                // defaults to defaultHookTimeout, see WithHookTimeout
	wakeWindow             WakeWindowReader                                             // nil is valid: no short probe interval after a wake, see WithWakeProbe
	wakeProbeInterval      time.Duration
	liveness               *LivenessTracker                                          // per-container liveness failure counts, in memory only, see LivenessTracker
	fenceCtx               func(ctx context.Context, service string) context.Context // nil means unfenced
	homeNode               *string                                                   // nil means unchecked, see WithHomeNode
	spreadNodes            *SpreadNodeState                                          // set only on teardown controllers
	instanceID             string                                                    // empty means no instance-ownership check, see WithInstanceID
	// egressReadyBudget/egressReadyPollInterval override
	// defaultEgressReadyBudget/defaultEgressReadyPollInterval (egress.go);
	// zero means "use the default", see effectiveEgressReadyBudget and
	// effectiveEgressReadyPollInterval. Tests are the only caller today,
	// shrinking both so a stuck-sidecar test doesn't have to wait out the
	// real 30s production budget.
	egressReadyBudget       time.Duration
	egressReadyPollInterval time.Duration

	rollouts             RolloutRecorder           // nil is valid: rollout state just isn't recorded
	inspectFailThreshold func(context.Context) int // see WithInspectFailThreshold
	capturing            bool                      // rollout writes go to a spread capture, so the primary gate does not apply
	gateOn               bool                      // this pass holds the old release until the spread wrapper cuts over
	cutoverDeployed      bool                      // a release change deployed, so the deferred retire opens a drain window
	inspectMu            sync.Mutex
	inspect              *inspectTrack
	servingImageID       string                                        // image ID of the last replica proven ready this pass
	stopGrace            time.Duration                                 // 0 uses defaultStopGrace
	removeAnonVolumes    func(context.Context) bool                    // nil keeps anonymous volumes, see WithRemoveAnonymousVolumes
	nextGraceUntil       func(service string, now time.Time) time.Time // nil holds only for previousReleaseHold
	workerStableAfter    func(ctx context.Context) time.Duration       // nil retires old workers at once
	previousReleaseHold  time.Duration                                 // 0 removes the previous release at cutover
	deployWindows        func(context.Context) deploysafety.Windows    // live override of the timings, see WithDeployWindows
	restartPolicy        func(context.Context) string                  // stored runtime setting, read per container create
	stopFirstDefault     func(context.Context) bool                    // nil means stop first, see WithStopFirstDefault
	requestHolder        RequestHolder                                 // nil never pauses requests, see WithRequestHolder
	namesRequeue         atomic.Bool                                   // a container's names changed or are due to, so ingress and this app run again soon
	overlapWarned        atomic.Bool                                   // the stateful overlap warning was already recorded
	elevatedCaps         func(context.Context) bool                    // nil fails closed: no elevated capability is applied, see WithElevatedCaps
	hostNetworkGrant     func(context.Context) bool                    // nil fails closed, see WithHostGrants
	devicesGrant         func(context.Context) bool                    // nil fails closed, see WithHostGrants
	deviceGrants         DeviceGrantLister                             // nil attaches no device, see WithDeviceGrants
	deviceNode           string
	deviceFS             dockerguard.DeviceFS
	// nodeCPULimit answers for remote nodes, see WithNodeCPULimit.
	nodeCPULimit func(nodeID string) docker.CPULimitSupport
	// deviceSkips holds why granted devices were left out of this pass.
	deviceSkips      []string
	workloadIdentity WorkloadIdentityMounts // nil adds no identity mount, see WithWorkloadIdentity
	dockerAPI        DockerAPISockets       // nil fails closed: no docker_api grant is applied, see WithDockerAPI
	policySwept      sync.Map               // container IDs already brought to the desired restart policy
	applied          AppliedConfigRecorder  // nil is valid: pending changes just aren't tracked
	releasedStore    ReleasedStore          // nil keeps no copy of released settings, see WithReleasedSettings
	releasedSealer   ReleasedSealer
	// releasedErr is set for a pass whose released settings cannot be read: what exists runs, nothing is created.
	releasedErr error
	// releaseNeedsApproval reports whether an environment holds saved changes back until a deploy.
	releaseNeedsApproval func(ctx context.Context, environmentID string) (bool, error)
	lastHeldUntil        time.Time
	now                  func() time.Time // nil uses time.Now; tests step a fake clock
	unconfirmedMu        sync.Mutex
	unconfirmed          map[string]*store.AppliedConfig // created but not yet proven ready, by container name
	backfilled           string                          // container whose older snapshot was completed, guarded by unconfirmedMu
	createdResolved      map[string]string               // resolved env and file fingerprint of new containers, guarded by unconfirmedMu
	pinnedPortRetry      time.Duration                   // see WithPinnedPortRetry
	reviveWatch          time.Duration                   // see WithReviveWatch
	handoffBackoff       *HandoffBackoff                 // failed stop-first handoffs, see WithHandoffBackoff
	pendingReady         *PendingReadiness               // nil keeps the blocking readiness wait, see WithReadinessRequeue
	readinessRequeue     time.Duration
	deferReadiness       bool              // this run uses pendingReady: set per run from the strategy
	retained             RetainedDeploys   // nil means no service is a retained deploy URL
	restartBackoff       *RestartBackoff   // nil disables crash restart backoff, see WithRestartBackoff
	meshPaths            meshpath.Resolver // nil is valid: remote ports stay on loopback, see WithMeshPaths
	meshRetry            func(context.Context) time.Duration
	meshWaitMu           sync.Mutex
	meshWaitStreak       int
	gateDefaults         *deploysafety.Effective // nil: one readiness pass is enough, see WithStabilityGate
	gateSource           DeploySafetySource
	gateRecorder         GateRecorder
	gateTick             time.Duration
	drain                *DrainTracker
	undo                 instantundo.Config
	undoSwitch           func(context.Context) bool
	sidecarsOn           bool // the service declares sidecars, so removing an app container also removes its companions
	pinner               RollbackPinner
	exitRecorder         ExitRecorder                        // nil is valid: exits are only reported, not captured
	startupWatch         time.Duration                       // see WithStartupWatch
	nodeRecovering       bool                                // see WithNodeRecovering
	dependsOnTimeout     func(context.Context) time.Duration // nil waits forever, see WithDependsOnTimeout
	dependsOnMu          sync.Mutex
	dependsOnSince       map[string]dependencyWait // first pass a service waited on a dependency
	startAfter           StartAfter                // nil ignores start-after, see WithStartAfter
	startAfterLimit      func(context.Context) time.Duration
	startAfterSince      time.Time               // guarded by dependsOnMu
	volumeWrites         volumeWriteMemo         // last volume write check per container, see probeVolumeWrites
	replicaIndexes       replicaIndexFilter      // zero value runs every replica, see WithReplicaIndexes
	keptIdx              []int                   // committed replica indexes on this node outside its plan, spared whatever the release until the spread commits
	spreadTargets        []string                // this pass's targets, for FinishSpread
	spreadDesired        *store.DesiredService   // this pass's desired state, for FinishSpread
	hookPending          bool                    // a deferred post-deploy hook waits for FinishSpread
	preDeployPending     bool                    // replica 0 has not shown its pre-deploy command finished, see PreDeployPending
	unprovenRemoved      bool                    // this pass removed a replica 0 whose pre-deploy command never ran
	unprovenReleased     []docker.ContainerState // stopped releases that replica had taken over from
}

// Option configures optional Controller behavior.
type Option func(*Controller)

// WithHTTPClient overrides the client used for readiness probes.
// Defaults to http.DefaultClient; tests override this to point at a
// fake transport rather than making real HTTP calls to a real client.
func WithHTTPClient(c *http.Client) Option {
	return func(ctrl *Controller) { ctrl.httpClient = c }
}

// WithReadyBudget overrides how long Reconcile waits for a freshly
// started container to pass its readiness probe before giving up.
// Defaults to 60s. A service's own store.ServiceHealth.ReadyTimeout, when
// set, takes precedence over this construction-time value; see
// effectiveReadyBudget.
func WithReadyBudget(d time.Duration) Option {
	return func(ctrl *Controller) { ctrl.readyBudget, ctrl.readyBudgetPinned = d, true }
}

// WithSecretResolver enables container creation to fill in
// secret-backed env vars (store.DesiredService.SecretEnv). Without one
// configured (the default), a service that declares any secret-backed
// env var fails Reconcile loudly rather than silently starting a
// container missing a variable it needs, the same "fail loudly" choice
// internal/deploy.Pipeline makes at save time.
func WithSecretResolver(r SecretResolver) Option {
	return func(ctrl *Controller) { ctrl.secretResolver = r }
}

// WithDeployRecorder enables recording the deploy_count
// metric every time Reconcile actually performs a deploy cutover.
// Without one configured (the default), Reconcile behaves exactly as
// before, deploys just aren't measured.
func WithDeployRecorder(r DeployRecorder) Option {
	return func(ctrl *Controller) { ctrl.deployRecorder = r }
}

// WithMeshDNSAddr points every container this controller creates at addr,
// a bare nameserver IP (never "ip:port": neither Docker's DNS HostConfig
// field nor a container's own resolv.conf supports a non-standard
// nameserver port, confirmed live while building this option, see
// cmd/levelrail/mesh.go's dockerNameserverPort doc comment), as an
// additional nameserver ahead of whatever Docker's own resolver would
// otherwise configure (docker.ContainerSpec.DNS). Without one configured
// (the default, empty string), Reconcile behaves exactly as before this
// field existed: no DNS override at all. addr is expected to already be a
// real, container-reachable address (cmd/levelrail/mesh.go's
// containerDNSAddr resolves Docker's own bridge gateway IP, only once the
// mesh DNS server is confirmed bound to port 53); this controller does
// not validate it.
func WithMeshDNSAddr(addr string) Option {
	return func(ctrl *Controller) { ctrl.meshDNSAddr = addr }
}

// WithMeshZone makes resolveDatabaseField resolve a database env var's
// host to that database's mesh DNS name (<dbName>.<zone>, the same name
// internal/reconcile/mesh's own refreshDNS already publishes for every
// database Placement) instead of its Docker container name. Without one
// configured (the default, empty string), host resolution is unchanged:
// the container name, reachable only via Docker's own embedded DNS on
// the database's own node. A zone with no matching WithMeshDNSAddr is
// still valid (the container's resolv.conf just wouldn't query it), but
// cmd/levelrail always wires both together from the same live mesh
// setup, never one without the other.
func WithMeshZone(zone string) Option {
	return func(ctrl *Controller) { ctrl.meshZone = zone }
}

// WithStorageTargets enables container creation to resolve
// store.DesiredService.StorageTargetID into S3_* env vars (resolveEnv's
// own doc comment). Without one configured (the default), a service that
// declares a StorageTargetID fails Reconcile loudly rather than silently
// starting a container missing the credentials it needs, the same
// "fail loudly" shape WithSecretResolver's own absence already produces
// for SecretEnv.
func WithStorageTargets(s StorageTargetStore) Option {
	return func(ctrl *Controller) { ctrl.storageTargets = s }
}

// WithRegistryCredentials enables resolving
// store.DesiredService.RegistryCredentialID into real pull credentials,
// the same "fail loudly if declared but unconfigured" shape
// WithStorageTargets establishes: an unauthenticated pull silently
// succeeding for a service that explicitly asked for a private-registry
// credential would be a worse failure mode than Reconcile erroring.
func WithRegistryCredentials(s RegistryCredentialStore) Option {
	return func(ctrl *Controller) { ctrl.registryCreds = s }
}

// WithRegistryCredentialHostMatch lets a service with no attached credential pull with one saved for
// its image's registry host. enabled is read per pull; without it matching stays off.
func WithRegistryCredentialHostMatch(enabled func(context.Context) bool) Option {
	return func(ctrl *Controller) { ctrl.matchCredentialByHost = enabled }
}

// WithRegistryPullTokens mints pull-only bearers for built-in registry images while token mode is active.
// mint is build.RegistryTokenService.MintPullForImage, read per call because the mode can change live.
func WithRegistryPullTokens(mint func(image string) (string, bool, error), active func() bool) Option {
	return func(ctrl *Controller) { ctrl.pullTokens, ctrl.pullTokenActive = mint, active }
}

// WithDatabaseAttachments enables container creation to resolve
// store.DesiredService.DatabaseEnv/DatabaseAttachment into real
// connection env vars, the same "fail loudly if declared but
// unconfigured" shape WithStorageTargets already establishes: a service
// declaring a { from: ... } env var with no database store configured
// fails Reconcile rather than silently starting a container missing the
// value it needs.
func WithDatabaseAttachments(s DatabaseAttachmentStore) Option {
	return func(ctrl *Controller) { ctrl.databases = s }
}

// WithVaultSettings enables container creation to resolve
// store.DesiredService.VaultEnv against the platform's own Vault
// connection config, the same "fail loudly if declared but unconfigured"
// shape WithStorageTargets already establishes. Both this and
// WithVaultResolver are needed for a VaultEnv entry to resolve; either
// missing is treated as "not configured" (see resolveEnv).
func WithVaultSettings(s VaultSettingsStore) Option {
	return func(ctrl *Controller) { ctrl.vaultSettings = s }
}

// WithVaultResolver enables container creation to read a VaultEnv
// entry's live value from an external Vault instance, the same
// "fail loudly if declared but unconfigured" shape WithVaultSettings
// establishes.
func WithVaultResolver(r VaultResolver) Option {
	return func(ctrl *Controller) { ctrl.vaultResolver = r }
}

// WithLegacyVaultPrefixes supplies the live allowed path prefixes for unvetted legacy Vault refs.
func WithLegacyVaultPrefixes(f func(context.Context) []string) Option {
	return func(ctrl *Controller) { ctrl.legacyVaultPrefixes = f }
}

// WithSecretSources enables resolving secret:// env references. The func is
// read at resolve time so boot order does not matter; nil or a nil result
// means not configured and a declared reference then fails closed.
func WithSecretSources(f func() SecretSources) Option {
	return func(ctrl *Controller) { ctrl.secretSources = f }
}

// WithProjectEnv enables resolving store.DesiredService.ProjectID's
// shared env vars as resolveEnv's base layer. Unlike WithSecretResolver/
// WithStorageTargets, a service with a ProjectID but no ProjectEnvStore
// configured does not fail Reconcile: a project is purely an
// organizational label (internal/api/projects.go's own doc comment), so
// assigning one must never be able to break an otherwise-healthy
// service's deploys, project vars are just silently skipped.
func WithProjectEnv(s ProjectEnvStore) Option {
	return func(ctrl *Controller) { ctrl.projectEnv = s }
}

// WithOrganizationEnv enables resolving the organization that owns
// store.DesiredService.ProjectID's project into that organization's
// shared env vars, applied as resolveEnv's base layer beneath
// WithProjectEnv. Same "purely an organizational label" reasoning as
// WithProjectEnv: a ProjectID with no WithOrganizationEnv configured
// does not fail Reconcile, organization vars are just silently skipped.
func WithOrganizationEnv(s OrganizationEnvStore) Option {
	return func(ctrl *Controller) { ctrl.orgEnv = s }
}

// WithEnvironmentEnv enables resolving store.DesiredService.EnvironmentID's
// shared env vars as resolveEnv's middle layer, applied above
// WithProjectEnv/WithOrganizationEnv and below the service's own Env.
// Same "purely an organizational label" reasoning as WithProjectEnv: a
// service with an EnvironmentID but no EnvironmentEnvLister configured
// does not fail Reconcile, environment vars are just silently skipped.
func WithEnvironmentEnv(s EnvironmentEnvLister) Option {
	return func(ctrl *Controller) { ctrl.environmentEnv = s }
}

// WithAppIntegrations enables resolving this service's attached
// internal/integrations catalog entries as resolveEnv's own layer, at
// the same tier as WithProjectEnv/WithOrganizationEnv/WithEnvironmentEnv:
// applied below the service's own Env, so an operator's own same-named
// env var always wins over an integration's default. A service with no
// AppIntegrationStore configured just skips this layer entirely.
func WithAppIntegrations(s AppIntegrationStore) Option {
	return func(ctrl *Controller) { ctrl.appIntegrations = s }
}

// WithNetworkPrefix sets the Docker network naming prefix
// (NetworkName's own doc comment) every per-app network this
// Controller creates uses: callers pass brand.Brand.ShortName,
// following the same "pass the resolved value in, don't import
// internal/brand here" convention internal/network.WithShortName
// already establishes, since brand.ShortName is runtime-configurable
// and this package (like internal/spec.ReservedLabelPrefix) has no
// business depending on that config directly. Without one configured
// (the default, empty string), defaultNetworkPrefix is used instead.
func WithNetworkPrefix(prefix string) Option {
	return func(ctrl *Controller) { ctrl.networkPrefix = prefix }
}

// WithInstanceID enables staleContainers' instance-ownership check:
// callers pass store.GetOrCreateInstanceID's result, the same "pass the
// resolved value in, don't import internal/store here" convention
// WithNetworkPrefix already establishes for brand.ShortName. Without one
// configured (the default, empty string), every container matching this
// service's own name pattern is treated as this service's own, exactly
// this package's behavior before instance labeling existed: an empty
// instanceID here isn't a degraded mode, it's what every caller that
// hasn't been updated for cross-instance safety yet still gets.
func WithInstanceID(id string) Option {
	return func(ctrl *Controller) { ctrl.instanceID = id }
}

// WithFence stamps each pass and teardown with the service's current placement token, so a destructive call
// that outlives a move is refused by the agent or the control plane.
func WithFence(f func(ctx context.Context, service string) context.Context) Option {
	return func(ctrl *Controller) { ctrl.fenceCtx = f }
}

// WithHookRunRecorder enables persisting every pre/post-deploy hook run's
// outcome. Without one configured (the default), configured hooks still
// execute and still gate the deploy exactly the same way; only the
// persisted-for-later-viewing record is skipped.
func WithHookRunRecorder(r HookRunRecorder) Option {
	return func(ctrl *Controller) { ctrl.hookRuns = r }
}

// WithPreDeployCheck vets a pre-deploy command before it runs. The returned notice is kept with the
// hook run; an error stops the command from running and fails the hook.
func WithPreDeployCheck(check func(ctx context.Context, command string) (string, error)) Option {
	return func(ctrl *Controller) { ctrl.preDeployCheck = check }
}

// WithAutoHost resolves the generated hostname of an app that has no domain, for ${apps.x.url}.
func WithAutoHost(resolve func(ctx context.Context, app string) (string, bool)) Option {
	return func(ctrl *Controller) { ctrl.autoHost = resolve }
}

// WithLivenessTracker shares one liveness failure history across every
// controller a caller builds, which is what makes the failure threshold
// mean anything: without it each Controller keeps its own, and a caller
// that rebuilds its controllers every reconcile pass (cmd/levelrail)
// would never count past a single failure.
func WithLivenessTracker(t *LivenessTracker) Option {
	return func(ctrl *Controller) {
		if t != nil {
			ctrl.liveness = t
		}
	}
}

// RetainedDeploys bounds the retries of retained deploy-URL services (a past
// deploy kept at its own hostname). *deployurls.Guard satisfies it.
type RetainedDeploys interface {
	// NoteUnready records a readiness failure; stopped is true once the
	// service was suspended because it failed too many times in a row.
	NoteUnready(ctx context.Context, service string) (retained, stopped bool, err error)
	NoteReady(service string)
	IsRetained(ctx context.Context, service string) bool
}

// retainedAsleep is true for a deploy-URL copy still marked sleeping: a stray
// unsuspend (project start, bulk start) must not boot a second copy of the app.
func (c *Controller) retainedAsleep(ctx context.Context) bool {
	a, ok := c.retained.(interface {
		Asleep(ctx context.Context, service string) bool
	})
	return ok && a.Asleep(ctx, c.serviceName)
}

// WithRetainedDeploys makes retained deploy services stop retrying after
// repeated readiness failures instead of looping with the crash backoff.
func WithRetainedDeploys(r RetainedDeploys) Option {
	return func(ctrl *Controller) { ctrl.retained = r }
}

// WithRestartBackoff shares one crash restart backoff across every
// controller a caller builds, for the same reason as WithLivenessTracker.
func WithRestartBackoff(b *RestartBackoff) Option {
	return func(ctrl *Controller) { ctrl.restartBackoff = b }
}

// WithHookTimeoutSource reads the hook bound at run time, so a changed runtime setting
// applies to the next deploy without a restart.
func WithHookTimeoutSource(f func(ctx context.Context) time.Duration) Option {
	return func(ctrl *Controller) { ctrl.hookTimeoutSource = f }
}

// WithHookTimeout overrides how long a single pre/post-deploy hook
// command may run before it's treated as failed. Defaults to
// defaultHookTimeout.
func WithHookTimeout(d time.Duration) Option {
	return func(ctrl *Controller) {
		// A zero or negative limit would fail every hook at once, so it keeps the default.
		if d > 0 {
			ctrl.hookTimeout = d
		}
	}
}

// WithEgressReadyBudget overrides how long waitEgressReady (egress.go)
// waits for a freshly created egress sidecar to confirm its enforcement
// rules are installed before giving up. Defaults to
// defaultEgressReadyBudget.
func WithEgressReadyBudget(d time.Duration) Option {
	return func(ctrl *Controller) { ctrl.egressReadyBudget = d }
}

// WithEgressReadyPollInterval overrides how often waitEgressReady
// rechecks a not-yet-ready egress sidecar. Defaults to
// defaultEgressReadyPollInterval.
func WithEgressReadyPollInterval(d time.Duration) Option {
	return func(ctrl *Controller) { ctrl.egressReadyPollInterval = d }
}

// New builds a Controller for serviceName.
func New(serviceName string, svcStore ServiceStore, runtime docker.Runtime, opts ...Option) *Controller {
	ctrl := &Controller{
		serviceName:    serviceName,
		store:          svcStore,
		runtime:        runtime,
		httpClient:     &http.Client{Timeout: defaultHookTimeout, Transport: netguard.DefaultTrust.Transport(nil)},
		readyBudget:    defaultReadyBudget,
		hookTimeout:    defaultHookTimeout,
		liveness:       NewLivenessTracker(),
		handoffBackoff: NewHandoffBackoff(),
	}
	if ts, ok := svcStore.(TraceStore); ok {
		ctrl.traceStore = ts
	}
	if ns, ok := svcStore.(NapStore); ok {
		ctrl.napStore = ns
	}
	for _, opt := range opts {
		opt(ctrl)
	}
	return ctrl
}

// Name implements reconcile.Controller.
func (c *Controller) Name() string { return ControllerName(c.serviceName) }

// ControllerName is Name's naming convention, usable without a *Controller.
func ControllerName(serviceName string) string { return "application/" + serviceName }

// IsServiceControllerName reports whether name is one service's controller
// (or its node-offline stand-in), as opposed to a fleet-wide application controller.
func IsServiceControllerName(name string) bool {
	svc, ok := strings.CutPrefix(name, "application/")
	return ok && svc != "" && svc != "delete-finalizer" && svc != "network-cleanup" && !strings.Contains(svc, "/")
}

func (c *Controller) fenced(ctx context.Context) context.Context {
	if c.fenceCtx == nil {
		return ctx
	}
	return c.fenceCtx(ctx, c.serviceName)
}

// ReasonMaintenanceHold is the result reason while DesiredService.MaintenanceHold is set.
const ReasonMaintenanceHold = "MaintenanceHold"

// Reconcile implements reconcile.Controller.
func (c *Controller) Reconcile(ctx context.Context) (reconcile.Result, error) {
	ctx = c.fenced(ctx)
	started, err := c.store.GetDesiredService(ctx, c.serviceName)
	if err == nil && c.builtForOtherHome(started) {
		// The move owns the containers left here, and the pass its nudge queued runs on the new node.
		return reconcile.Result{}, nil
	}
	c.deviceSkips = nil
	c.mountNote = ""
	result, rerr := c.reconcileDesired(ctx, started, err)
	if c.mountNote != "" {
		result.Conditions = append(result.Conditions, reconcile.Condition{
			Type: "BindMount", Status: reconcile.ConditionUnknown, Reason: ReasonBindMountRemoteNodeUnchecked, Message: c.mountNote,
		})
	}
	if len(c.deviceSkips) > 0 {
		result.Conditions = append(result.Conditions, reconcile.Condition{
			Type: "DeviceAccess", Status: reconcile.ConditionFalse, Reason: "DeviceUnavailable",
			Message: strings.Join(c.deviceSkips, "; "),
		})
	}
	if err != nil || started == nil {
		return result, rerr
	}
	result = c.noteCPUWeight(ctx, started, result)
	// A deploy or restart that landed mid-pass owns the next verdict. Publishing
	// this one would stamp the old release's outcome on the new attempt; the
	// nudge that deploy sent already queues the next pass.
	now, gerr := c.store.GetDesiredService(ctx, c.serviceName)
	if errors.Is(gerr, store.ErrServiceNotFound) {
		// Deleted mid-pass: the delete's teardown may have run before this pass created containers, so remove them here.
		if terr := c.Teardown(ctx); terr != nil {
			return notReady("TeardownAfterDeleteFailed", terr), fmt.Errorf("application/%s: teardown after delete: %w", c.serviceName, terr)
		}
		return reconcile.Result{}, nil
	}
	if gerr == nil && now != nil && desiredChanged(started, now) {
		// A suspend pass already removed the containers: its verdict is the truth until the next pass.
		if started.Suspended && !now.Suspended {
			return result, rerr
		}
		return reconcile.Result{}, nil
	}
	c.trackInspect(ctx, started, result)
	return result, rerr
}

// reconcileDesired runs one pass against the desired state Reconcile read.
func (c *Controller) reconcileDesired(ctx context.Context, desired *store.DesiredService, err error) (reconcile.Result, error) {
	if errors.Is(err, store.ErrServiceNotFound) {
		// Not a failure: a controller can be registered for a service
		// before its first deploy has ever written desired state.
		return unknownResult("NoDesiredState"), nil
	}
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("application/%s: get desired service: %w", c.serviceName, err)
	}

	c.readUndoSwitch(ctx)
	c.preDeployPending = !desired.Suspended && desired.Hooks != nil && desired.Hooks.PreDeploy != "" && c.replicaIndexes.holdsPrimary()

	if err := c.dropRevokedDevices(ctx, desired); err != nil {
		return notReady("DeviceRevokeFailed", err), fmt.Errorf("application/%s: revoke device: %w", c.serviceName, err)
	}

	// A maintenance hold wins over everything else: the holder (a mail
	// restore swapping the data volume) owns the containers until it clears it.
	if desired.MaintenanceHold != "" {
		return unknownResult(ReasonMaintenanceHold), nil
	}

	c.keptIdx, c.spreadTargets, c.spreadDesired, c.hookPending = nil, nil, nil, false
	c.gateOn, c.cutoverDeployed = false, false
	if c.replicaIndexes.set && len(c.replicaIndexes.indexes) == 0 {
		return c.cleanSpreadNode(ctx)
	}

	desired = c.withIncarnation(ctx, desired)
	var relErr error
	ctx, desired, relErr = c.withReleased(ctx, desired)
	// A stop needs no settings, so an unreadable copy never keeps an app running.
	c.releasedErr = nil
	if errors.Is(relErr, ErrReleasedSettingsUnreadable) {
		// Restarting what exists releases nothing, so the pass goes on and only a create fails.
		c.releasedErr = relErr
	} else if relErr != nil && !desired.Suspended {
		return notReady("StoreError", relErr), fmt.Errorf("application/%s: %w", c.serviceName, relErr)
	}
	desired = c.withPolicyCaps(ctx, desired)
	c.sidecarsOn = len(desired.Sidecars) > 0

	if !desired.Suspended {
		// A failed listing is reported by the later steps, which never touch a paused container.
		listed, _ := c.listPrefix(ctx, c.serviceName)
		owned := c.filterStale(withNamePrefix(listed, c.serviceName+"-"), nil)
		if backupHeld(owned) {
			return heldResult(), nil
		}
		if err := c.endNap(ctx, desired); err != nil {
			return notReady("WakeFailed", err), fmt.Errorf("application/%s: end nap: %w", c.serviceName, err)
		}
		if err := c.resumeOrphans(ctx, owned); errors.Is(err, errPausedMidPass) {
			return heldResult(), nil
		} else if err != nil {
			return notReady("ResumeFailed", err), fmt.Errorf("application/%s: %w", c.serviceName, err)
		}
	}

	// Suspended is an operator-requested stop (DesiredService.Suspended's
	// own doc comment): converge to zero containers and return early,
	// same containers-only teardown removeStale already performs after a
	// deploy, just with keep=nil instead of the new replica set.
	if desired.Suspended || c.retainedAsleep(ctx) {
		c.preDeployPending = false
		// One container listing serves both teardowns: this runs for every
		// suspended app on every resync.
		listed, err := c.listPrefix(ctx, c.serviceName)
		if err != nil {
			err = fmt.Errorf("list containers for %s: %w", c.serviceName, err)
			return notReady("SuspendFailed", err), fmt.Errorf("application/%s: suspend: remove containers: %w", c.serviceName, err)
		}
		// The bare name also matches other services, so keep only this one's replicas and sidecars.
		all := withNamePrefix(listed, c.serviceName+"-")
		idled := c.filterStale(all, nil)
		if backupHeld(idled) {
			// The stop waits for the backup, which would otherwise archive an app killed mid-write.
			return heldResult(), nil
		}
		c.restartBackoff.noteIdled(idled)
		if idled, err = c.dropParked(ctx, idled); err != nil {
			return notReady("SuspendFailed", err), fmt.Errorf("application/%s: suspend: remove parked release: %w", c.serviceName, err)
		}
		var napping []string
		var dropped string
		if desired.Suspended {
			napping, dropped, err = c.holdNap(ctx, desired, idled, len(c.filterEgressSidecars(all)))
			if err != nil {
				return notReady("SuspendFailed", err), fmt.Errorf("application/%s: nap: %w", c.serviceName, err)
			}
			if napping != nil {
				idled = c.filterStale(all, napping)
			}
		}
		if err := c.removeContainers(ctx, idled); err != nil {
			return notReady("SuspendFailed", err), fmt.Errorf("application/%s: suspend: remove containers: %w", c.serviceName, err)
		}
		if dropped != "" {
			if err := c.swapNap(ctx, dropped, ""); err != nil {
				return notReady("SuspendFailed", err), fmt.Errorf("application/%s: end nap: %w", c.serviceName, err)
			}
		}
		// Sleep only idles web; workers stop on an operator suspend.
		if desired.Suspended {
			if err := c.removeContainers(ctx, c.filterWorkers(listed, nil)); err != nil {
				return notReady("SuspendFailed", err), fmt.Errorf("application/%s: suspend: %w", c.serviceName, err)
			}
		}
		result := unknownResult("Suspended")
		if c.retained != nil && desired.Suspended && c.retained.IsRetained(ctx, c.serviceName) {
			result = unknownResult(reasonRetainedDeployStopped)
		}
		result.Conditions = append(result.Conditions, c.reconcileEgressWith(ctx, c.filterEgressSidecars(all), nil, desired))
		return result, nil
	}

	// An app created for a git build carries a placeholder tag until its
	// first build lands a real image (appspec.PendingImageTag). Pulling it
	// would fail with a registry "pull access denied" that reads as a
	// broken deploy rather than one that has not happened yet.
	if appspec.IsPendingImage(desired.Image) {
		if published, err := c.staticSitePublished(ctx); err != nil {
			return notReady("StoreError", err), fmt.Errorf("application/%s: get static site: %w", c.serviceName, err)
		} else if published {
			return ready(ReasonStaticSitePublished), nil
		}
		return unknownResult("AwaitingFirstBuild"), nil
	}

	if blocked := c.dependencyBlock(ctx, desired); blocked != nil {
		return *blocked, nil
	}

	if blocked := c.startAfterBlock(ctx, desired); blocked != nil {
		return *blocked, nil
	}

	if blocked := c.gpuPlacementBlock(ctx, desired); blocked != nil {
		return *blocked, nil
	}

	// An existing container keeps the mounts it was created with, so saved ones say nothing about it.
	if c.releasedErr == nil {
		if blocked := c.mountBlock(desired); blocked != nil {
			return *blocked, nil
		}
	}

	if blocked := c.meshWaitBlock(ctx, desired); blocked != nil {
		return *blocked, nil
	}

	// A failed read leaves the running containers alone rather than recreating them without devices.
	desired, err = c.withDeviceGrants(ctx, desired)
	if err != nil {
		return notReady("StoreError", err), fmt.Errorf("application/%s: %w", c.serviceName, err)
	}

	// Defensive, not redundant: store.SaveDesiredService already
	// defaults an empty Strategy/zero Replicas before persisting, but
	// GetDesiredService's caller here is this package's own tests (and
	// any future direct store construction) constructing a
	// store.DesiredService{} literal by hand, which never goes through
	// SaveDesiredService at all. Reconcile must behave identically to
	// today's single-container-blue-green shape for every one of those,
	// the same "this field is never ambiguous regardless of who
	// constructs the struct" guarantee DesiredService's own doc comment
	// promises.
	replicas := desired.Replicas
	if replicas <= 0 {
		replicas = store.DefaultReplicas
	}
	strategy := desired.Strategy
	if strategy == "" {
		strategy = store.DefaultDeployStrategy
	}

	c.gateOn = c.spreadGateApplies(desired, strategy)
	targets := c.replicaIndexes.targets(replicas, func(i int) string {
		return replicaContainerName(c.serviceName, NameImage(*desired), desired.RestartNonce, i)
	})
	c.spreadTargets, c.spreadDesired = targets, desired
	// Workers live on the primary node only; a node that lost it drops them.
	if !c.replicaIndexes.holdsPrimary() {
		if err := c.removeWorkers(ctx, nil); err != nil {
			return notReady(reasonProcessFailed, err), fmt.Errorf("application/%s: %w", c.serviceName, err)
		}
	}
	c.keptIdx = append(c.keptIdx, c.replicaIndexes.keep...)
	if c.replicaIndexes.set && len(targets) == 0 {
		// The plan shrank between the wrapper's read and ours: nothing to run, only retire.
		if err := c.retireStale(ctx, nil, desired, false); err != nil {
			return notReady("SpreadCleanupFailed", err), fmt.Errorf("application/%s: spread cleanup: %w", c.serviceName, err)
		}
		return ready("SpreadCleaned"), nil
	}

	ps, procs, perr := c.loadProcesses(ctx)
	if perr != nil {
		return notReady(reasonProcessStore, perr), fmt.Errorf("application/%s: processes: %w", c.serviceName, perr)
	}
	if blocked, berr := c.releaseGate(ctx, ps, procs, desired); blocked != nil {
		c.coverNotReady(ctx, targets, desired, blocked)
		return *blocked, berr
	}
	if blocked, berr := c.gatePreDeploy(ctx, targets, desired); blocked != nil {
		c.coverNotReady(ctx, targets, desired, blocked)
		return *blocked, berr
	}

	c.servingImageID = ""
	// Rolling retires per step and recreate skips converged targets, so both keep the blocking wait.
	c.deferReadiness = c.pendingReady != nil && strategy == strategyBlueGreen
	// Revive before the desired release's readiness wait: a dead serving
	// release must not stay down for the whole wait of a failing deploy.
	c.reviveIfDead(ctx, targets, desired, true)
	if c.releasedErr != nil && (strategy == strategyRecreate || strategy == strategyRolling) {
		// Both may remove containers before the new ones exist, and these could not be created again.
		strategy = strategyBlueGreen
	}
	var result reconcile.Result
	switch strategy {
	case strategyBlueGreen:
		result, err = c.reconcileBlueGreen(ctx, targets, desired)
	case strategyRecreate:
		result, err = c.reconcileRecreate(ctx, targets, desired)
	case strategyRolling:
		result, err = c.reconcileRolling(ctx, targets, desired)
	default:
		// Reachable only if something bypassed internal/spec's schema
		// validation (a hand-built DesiredService, or the schema's own
		// enum drifting from this list): an unrecognized strategy is
		// reported, never silently treated as blue-green, since guessing
		// wrong here means guessing wrong about whether it's safe to
		// remove an old container.
		return notReady("StrategyUnrecognized", fmt.Errorf("unrecognized deploy strategy %q", strategy)), nil
	}
	if errors.Is(err, errPausedMidPass) {
		return heldResult(), nil
	}
	if isReady(result) {
		if c.namesRequeue.Swap(false) && result.RequeueAfter == 0 {
			// No Docker event follows a reconnect, and ingress moves only after this Ready is stored.
			result.RequeueAfter = aliasRestoreRequeue
		}
		// Recover first so RecordRollout then supersedes the older serving rows.
		c.recoverRestart(ctx, desired)
		c.recordRollout(ctx, desired, store.RolloutStateServing, c.servingImageID)
		// A spread is settled in FinishSpread, once every node is proven.
		if !c.replicaIndexes.set {
			c.settleReleased(ctx)
		}
		if ps != nil {
			if werr := c.reconcileWorkers(ctx, procs, desired); werr != nil {
				result = notReady(reasonProcessFailed, werr)
				err = errors.Join(err, fmt.Errorf("application/%s: %w", c.serviceName, werr))
			}
		}
	} else {
		c.coverNotReady(ctx, targets, desired, &result)
	}
	result.Conditions = append(result.Conditions, c.reconcileBroker(ctx, targets))
	return c.appendVolumeWriteCondition(c.appendEgressCondition(ctx, result, targets, desired), targets), err
}

func isReady(r reconcile.Result) bool {
	for _, cond := range r.Conditions {
		if cond.Type == reconcile.ConditionTypeReady {
			return cond.Status == reconcile.ConditionTrue
		}
	}
	return false
}

// Teardown stops and removes every container this controller owns,
// including any egress sidecar: removeStale's own ownsContainer-based
// matching never sees a sidecar (egressSidecarSuffix's own doc comment
// on why), so it needs its own explicit cleanup call here rather than
// being swept up for free.
// Callers must call it themselves right after deleting desired state:
// Reconcile treats ErrServiceNotFound as "not deployed yet," not "stop
// everything," so a deleted service is never reconciled again otherwise.
func (c *Controller) Teardown(ctx context.Context) error {
	if c.spreadNodes != nil {
		release, err := c.spreadNodes.Hold(ctx, c.serviceName)
		if err != nil {
			return err
		}
		defer release()
	}
	ctx = c.fenced(ctx)
	if c.dockerAPI != nil {
		c.dockerAPI.Revoke(c.serviceName)
	}
	c.sidecarsOn = true
	if err := c.removeStale(ctx, nil); err != nil {
		return err
	}
	if err := c.removeWorkers(ctx, nil); err != nil {
		return err
	}
	if err := c.removeAllSidecars(ctx); err != nil {
		return err
	}
	if err := c.removeAllBrokerSidecars(ctx); err != nil {
		return err
	}
	return c.removeAllEgressSidecars(ctx)
}

// reconcileBlueGreen is today's original single-replica shape (this
// package's own doc comment: create new alongside old, wait for
// readiness, then remove every other container), generalized to
// targets' full replica set: every target is ensured running (and, if
// freshly started, ready) before any stale container, old-image or
// excess-replica alike, is removed. The safety property is unchanged
// from the single-replica case, just applied to a set instead of one
// container: the new set is fully proven healthy before the old set is
// torn down, so a bad deploy never has a moment where nothing healthy is
// serving.
func (c *Controller) reconcileBlueGreen(ctx context.Context, targets []string, desired *store.DesiredService) (reconcile.Result, error) {
	if c.deferReadiness {
		c.abortSupersededPending(ctx, targets)
	}
	anyDeployed := false
	var present []string
	var missing error
	for i, target := range targets {
		deployed, err := c.ensureReplicaRunning(ctx, target, i, desired)
		if errors.Is(err, ErrReleasedSettingsUnreadable) {
			// The other replicas may still exist and only need a start.
			missing = err
			continue
		}
		if err != nil {
			c.pruneSupersededPrevious(ctx, targets)
			return notReady(deployed.reason, err), fmt.Errorf("application/%s: %w", c.serviceName, err)
		}
		if deployed.pending {
			return c.pendingResult(target), nil
		}
		anyDeployed = anyDeployed || deployed.justDeployed
		present = append(present, target)
	}
	if missing != nil {
		if len(present) > 0 && !desired.RunsToCompletion() {
			_, err := c.steadyStateResult(ctx, present, desired)
			missing = errors.Join(missing, err)
		}
		return notReady(ReasonReleasedSettingsUnreadable, missing), fmt.Errorf("application/%s: %w", c.serviceName, missing)
	}

	// Every target is running and ready: retire the rest, holding the
	// previous release for WithPreviousReleaseHold if configured. A spread
	// node keeps it until every node is proven (FinishSpread).
	if err := c.ensureSidecars(ctx, targets, desired); err != nil {
		return notReady(releasedReason(err, reasonSidecarFailed), err), fmt.Errorf("application/%s: %w", c.serviceName, err)
	}
	if c.gateOn {
		return c.finishReconcile(ctx, targets, desired, anyDeployed)
	}
	if err := c.retireStale(ctx, targets, desired, anyDeployed); err != nil {
		// The important fact, a healthy set is serving, is still true; a
		// stray old container is a real problem but a lesser one, so
		// Status stays True with a reason that says exactly what's
		// incomplete, and the error still surfaces (and this step
		// retries, safely, on the next reconcile).
		return reconcile.Result{Conditions: []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue,
			Reason: "RunningStaleCleanupFailed", Message: err.Error(),
		}}}, fmt.Errorf("application/%s: cleanup stale containers: %w", c.serviceName, err)
	}

	return c.finishReconcile(ctx, targets, desired, anyDeployed)
}

// reconcileRecreate is the stop-everything-then-start-fresh strategy:
// simpler than blue-green (no old/new overlap to reason about, no
// container ever coexists with a different-image sibling), at the cost
// of a real downtime window between the stop and the new set becoming
// ready, exactly the tradeoff internal/spec's own strategy enum
// documents recreate as making.
//
// The no-op check at the top is load-bearing, not an optimization: a
// naive "always stop everything, then start everything" implementation
// would tear down and restart a perfectly healthy, already-converged
// replica set on every single resync tick (every reconcile.Engine pass,
// its own resyncInterval), which is a permanent recreate-loop
// bug, not a strategy. Reconcile must be idempotent (this codebase's own
// reconciler contract), so this only ever stops anything when the
// desired target set genuinely differs from what is currently running.
func (c *Controller) reconcileRecreate(ctx context.Context, targets []string, desired *store.DesiredService) (reconcile.Result, error) {
	allRunning := true
	for _, target := range targets {
		state, err := c.inspectByName(ctx, target)
		if err != nil {
			return notReady("InspectFailed", err), fmt.Errorf("application/%s: inspect %q: %w", c.serviceName, target, err)
		}
		if state == nil || !state.Running {
			allRunning = false
			break
		}
		// Option drift is create-time only, so a drifted target is not converged.
		if runtimeOptionsDrifted(state, desired) && c.imageLocal(ctx, desired.Image) {
			allRunning = false
			break
		}
	}
	completed := !allRunning && c.oneShotsDone(ctx, targets, desired)

	stale, err := c.staleContainers(ctx, targets)
	if err != nil {
		return notReady("InspectFailed", err), fmt.Errorf("application/%s: list stale containers: %w", c.serviceName, err)
	}
	if stale, err = c.dropParked(ctx, stale); err != nil {
		return notReady("CleanupFailed", err), fmt.Errorf("application/%s: remove parked containers: %w", c.serviceName, err)
	}

	if completed && len(stale) == 0 {
		return ready(ReasonCompleted), nil
	}
	if allRunning && len(stale) == 0 {
		if desired.RunsToCompletion() {
			reason, err := c.stillRunning(ctx, targets[0], desired)
			return notReady(reason, err), nil
		}
		return c.steadyStateResult(ctx, targets, desired)
	}

	// Genuinely converging: stop and remove every existing container for
	// this service, old-image and current-image target alike. keep=nil
	// (not targets) is deliberate: a currently-running target is not
	// reused/left in place the way blue-green would leave it, recreate's
	// whole point is that nothing old ever coexists with anything new,
	// so the "already-running, already-current" targets staleContainers
	// excluded above still need to go before ensureReplicaRunning
	// recreates them fresh below.
	existing, err := c.staleContainers(ctx, nil)
	if err != nil {
		return notReady("CleanupFailed", err), fmt.Errorf("application/%s: list existing containers: %w", c.serviceName, err)
	}
	if slices.ContainsFunc(existing, pausedNow) {
		return reconcile.Result{}, errPausedMidPass
	}
	// A refused network must not take the serving release down first.
	if err := c.ensureUserNetworks(ctx, desired); err != nil {
		return notReady("EnsureNetworkFailed", err), fmt.Errorf("application/%s: %w", c.serviceName, err)
	}
	stopped := func() {}
	if anyRunning(existing) {
		stopped = c.holdRequests(ctx)
	}
	err = c.removeContainers(ctx, existing)
	stopped()
	if err != nil {
		return notReady("CleanupFailed", err), fmt.Errorf("application/%s: stop existing containers: %w", c.serviceName, err)
	}

	woken := 0
	for i, target := range targets {
		deployed, err := c.ensureReplicaRunning(ctx, target, i, desired)
		if err != nil {
			return notReady(deployed.reason, err), fmt.Errorf("application/%s: %w", c.serviceName, err)
		}
		if deployed.woke {
			woken++
		}
	}

	return c.finishReconcile(ctx, targets, desired, woken < len(targets))
}

// finishReconcile records the deploy metric (if a real cutover happened
// this pass) and returns the final Ready condition, the shared tail
// every strategy's reconcile* method ends with.
func (c *Controller) finishReconcile(ctx context.Context, targets []string, desired *store.DesiredService, justDeployed bool) (reconcile.Result, error) {
	// Only the node holding replica 0 speaks for the cutover; the others would repeat it unproven.
	primary := c.replicaIndexes.holdsPrimary()
	if !justDeployed {
		if primary {
			c.recordAdoptedCutover(ctx, targets[0], desired)
		}
		if desired.RunsToCompletion() {
			return ready(ReasonCompleted), nil
		}
		return c.steadyStateResult(ctx, targets, desired)
	}

	// Every target was just (re)started and proven ready, so its
	// liveness history belongs to an instance that no longer exists.
	c.liveness.resetAll(c.serviceName, targets, time.Now())
	c.restartBackoff.retain(c.serviceName, targets)
	if c.gateOn {
		// Traffic has not moved until every node is proven, so the wrapper records the cutover.
		c.cutoverDeployed = true
	} else {
		if primary {
			c.recordGate(ctx, desired, targets[0], deploysafety.PhaseCutover, deploysafety.StatusPassed, "",
				fmt.Sprintf("traffic moved to %d ready replica(s)", len(targets)))
		}
		c.pinServing(ctx, desired)
	}

	// Runs once per deploy (this codebase's own DeployRecorder below
	// already treats "any target freshly (re)created this pass" as one
	// deploy event regardless of cause, image change or scale change
	// alike; the post-deploy hook follows that same, already-established
	// signal rather than inventing a second, narrower one), against
	// targets[0]: by this point every target is confirmed running and
	// ready, and any stale container has already been removed, so
	// targets[0] is the service's genuinely cut-over container. Unlike a
	// pre-deploy hook failure (ensureReplicaRunning's own rollback), a
	// post-deploy hook failure never undoes a cutover that already
	// succeeded: see runPostDeployHookIfConfigured's own doc comment.
	if c.replicaIndexes.set {
		// A spread runs the hook after the wrapper commits, once every node is proven.
		c.hookPending = true
	} else if err := c.runPostDeployHookIfConfigured(ctx, targets, desired); err != nil {
		return reconcile.Result{Conditions: []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue,
			Reason: "PostDeployHookFailed", Message: err.Error(),
		}}}, fmt.Errorf("application/%s: post-deploy hook: %w", c.serviceName, err)
	}
	// A spread is trusted only after the commit, in FinishSpread.
	if !c.replicaIndexes.set {
		c.promoteRelease(ctx, desired)
	}

	// Best-effort, secondary to the deploy itself: every target is
	// already confirmed running (and ready, and stale ones already
	// cleaned up) by this point, so a metrics-store hiccup is surfaced
	// through the returned error (which reconcile.Engine logs) without
	// downgrading Status away from True, the same "the important fact is
	// still true" shape this package's cleanup-failure paths already
	// establish.
	if c.deployRecorder != nil {
		if err := c.deployRecorder.RecordDeploy(ctx, c.serviceName, time.Now()); err != nil {
			return reconcile.Result{Conditions: []reconcile.Condition{{
				Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue,
				Reason: "DeployedMetricRecordFailed", Message: err.Error(),
			}}}, fmt.Errorf("application/%s: record deploy metric: %w", c.serviceName, err)
		}
	}
	c.traceSummary(ctx, desired, len(targets))
	return ready("Deployed"), nil
}

// replicaOutcome carries ensureReplicaRunning's own condition reason
// alongside its error, so a caller can build a notReady result with the
// specific step that failed (CreateFailed/StartFailed/ReadinessFailed/
// etc.) without ensureReplicaRunning needing to know how its caller
// constructs a reconcile.Result.
type replicaOutcome struct {
	justDeployed bool
	woke         bool // a wake of an already released container
	pending      bool // started but not ready yet, see WithReadinessRequeue
	reason       string
	imageID      string
}

// ensureReplicaRunning converges one replica: the right container
// exists, it is running, and it has passed its readiness probe.
//
// Readiness is re-derived on every pass, not only on the pass that
// created or restarted the container, so a replica that never passed a
// probe is never promoted to healthy (and so never permitted to retire
// the old container still serving in its place) purely because Docker
// reports it Running.
func (c *Controller) ensureReplicaRunning(ctx context.Context, target string, index int, desired *store.DesiredService) (replicaOutcome, error) {
	index = c.replicaIndexes.original(index)
	state, err := c.inspectByName(ctx, target)
	if err != nil {
		return replicaOutcome{reason: "InspectFailed"}, fmt.Errorf("inspect %q: %w", target, err)
	}
	if state != nil && pausedNow(*state) {
		return replicaOutcome{reason: "ContainerPaused"}, fmt.Errorf("%q: %w", target, errPausedMidPass)
	}

	if incarnationMismatch(state, desired) {
		if err := c.removeContainer(ctx, state.ID); err != nil {
			return replicaOutcome{reason: reasonIncarnationMismatch}, fmt.Errorf("remove %q left by an earlier life of the app: %w", target, err)
		}
		state = nil
	}

	// Only a container missing before any drift repair counts as self-healed here.
	unproven := index == 0 && c.unprovenRemoved
	wasMissing := state == nil && !unproven
	state, swapping := c.swapParked(ctx, target, state, desired)

	// Without the released settings nothing can be rebuilt, so drift stays until the copy is readable or replaced.
	if c.releasedErr == nil {
		var out replicaOutcome
		if state, out, err = c.repairDrift(ctx, target, state, desired); err != nil {
			return out, err
		}
	}

	if desired.RunsToCompletion() && state != nil {
		if out, done, err := c.settleOneShot(ctx, target, state, desired); done {
			return out, err
		}
	}

	if c.defersReadiness(desired) && state != nil && !state.Running {
		if out, ok, err := c.stoppedCandidate(ctx, target, state, desired); ok {
			return out, err
		}
	}

	if state != nil {
		var out replicaOutcome
		if state, out, err = c.settleNames(ctx, target, state, desired); err != nil {
			return out, err
		}
	}

	var released []docker.ContainerState
	justDeployed := false
	// created is narrower than justDeployed: true only when this pass
	// actually built a brand new container for target (createAndStart
	// ran), never when an existing, never-destroyed container merely
	// needed an ordinary Start. The pre-deploy hook keys off created, not
	// justDeployed: a container recovering from a crash (still the same
	// instance, never removed) is not a new deploy, and re-running a
	// migration on every crash restart would be wrong even though the
	// container transitions to Running either way.
	created := false
	switch {
	case state == nil && c.releasedErr != nil:
		// Before anything is stopped to make room for a container that cannot be created.
		return replicaOutcome{reason: ReasonReleasedSettingsUnreadable}, c.releasedErr
	case state == nil:
		if wanted := c.wantedImageID(ctx, desired); wasMissing && c.wasServing(ctx, wanted, desired) {
			if out, err := c.holdRepair(ctx, target, desired, healContainerMissing, "recreate the missing container"); err != nil {
				return out, err
			}
			defer func() {
				if created {
					c.recordSelfHeal(ctx, healContainerMissing, "recreated "+target+", the container was gone")
				}
			}()
		}
		var relErr error
		if released, relErr = c.releasePinnedPort(ctx, target, desired); relErr != nil {
			if unproven {
				relErr = errors.Join(relErr, c.restoreReleased(ctx, c.unprovenReleased))
			}
			return c.handoffFailed(ctx, desired, relErr)
		}
		if unproven {
			// The container removed at the start of this pass still owes its stopped previous release.
			released = append(released, c.unprovenReleased...)
		}
		if c.pendingReady != nil {
			// A pending candidate replaced under us still owes its stopped previous release.
			if prior, ok := c.pendingReady.take(c.serviceName, target); ok {
				released = append(released, c.locateReleased(ctx, prior.released)...)
			}
		}
		if len(released) == 0 {
			if released, relErr = c.recordedReleased(ctx, target); relErr != nil {
				return c.handoffFailed(ctx, desired, relErr)
			}
		}
		if err := c.runInitContainers(ctx, desired); err != nil {
			c.recordRolloutFailure(ctx, desired, err)
			c.markGateFailure(ctx, desired, reasonInitFailed)
			return replicaOutcome{reason: reasonInitFailed}, c.abortHandoff(ctx, target, released, err)
		}
		if err := c.startSidecars(ctx, target, desired, false); err != nil {
			c.recordRolloutFailure(ctx, desired, err)
			c.markGateFailure(ctx, desired, reasonSidecarFailed)
			return replicaOutcome{reason: reasonSidecarFailed}, c.abortHandoff(ctx, target, released, err)
		}
		if err := c.createAndStart(ctx, target, desired, released); err != nil {
			if errors.Is(err, errSuperseded) {
				return replicaOutcome{reason: reasonSuperseded}, c.abortSuperseded(ctx, target, released)
			}
			reason, err := c.createFailure(err)
			c.traceAbort(ctx, desired, target, reason, err)
			// Without this a blocked create leaves the optimistic "succeeded" attempt in place.
			c.recordRolloutFailure(ctx, desired, err)
			c.markGateFailure(ctx, desired, reason)
			return replicaOutcome{reason: reason}, c.abortHandoff(ctx, target, released, err)
		}
		justDeployed = true
		created = true
	case !state.Running:
		// Starting a parked release is a rollback, not a repair.
		stoppedBefore := !swapping && c.wasServing(ctx, state.ImageID, desired)
		if stoppedBefore {
			if out, err := c.holdRepair(ctx, target, desired, healContainerStopped, "restart the stopped container"); err != nil {
				return out, err
			}
		}
		c.noteExitAfterWake(ctx, state, desired)
		if held, restarts := c.restartBackoff.Quarantined(target); held {
			return replicaOutcome{reason: reasonQuarantined}, errors.New(deploysafety.QuarantineMessage(target, restarts))
		}
		if wait, restarts := c.restartBackoff.remaining(target, time.Now()); wait > 0 {
			return replicaOutcome{reason: reasonCrashLoopBackOff}, errors.New(deploysafety.CrashLoopMessage(target, restarts, wait))
		}
		// A pass that died after creating target left the old release stopped, or it was started again since.
		records, relErr := c.releasedRecords(ctx)
		unsettled := len(records) > 0
		if relErr == nil {
			released, relErr = c.releasePinnedPort(ctx, target, desired)
		}
		if relErr == nil && len(released) == 0 {
			released, relErr = c.recordedReleased(ctx, target)
		}
		if relErr != nil {
			relErr = fmt.Errorf("restart %q: %w", target, relErr)
			if unsettled {
				return c.handoffFailed(ctx, desired, relErr)
			}
			return replicaOutcome{reason: handoffReason(relErr)}, relErr
		}
		failed := func(reason string, err error) (replicaOutcome, error) {
			if len(released) == 0 {
				return replicaOutcome{reason: reason}, err
			}
			// Restarting a release that served before is not a rollout.
			if unsettled {
				c.recordRolloutFailure(ctx, desired, err)
				c.markGateFailure(ctx, desired, reason)
			}
			return replicaOutcome{reason: reason}, c.abortHandoff(ctx, target, released, err)
		}
		c.restartBackoff.recordRestart(target, time.Now())
		if stoppedBefore {
			c.recordSelfHeal(ctx, healContainerStopped, "restarted "+target+", the container had stopped")
		}
		c.forgetOnRestart(ctx, desired)
		if err := c.runInitContainers(ctx, desired); err != nil {
			return failed(releasedReason(err, reasonInitFailed), fmt.Errorf("restart %q: %w", target, err))
		}
		if err := c.startSidecars(ctx, target, desired, true); err != nil {
			return failed(releasedReason(err, reasonSidecarFailed), fmt.Errorf("restart %q: %w", target, err))
		}
		// The container's own network can go missing between reconcile
		// passes (an operator running docker network prune, or any other
		// external interference this codebase can't prevent): re-ensure
		// it before Start, the same guarantee createAndStart already
		// gives a fresh container, so a stopped container is never
		// permanently stuck retrying Start against a network that no
		// longer exists.
		if err := c.ensureAppNetwork(ctx, desired); err != nil {
			reason := "EnsureNetworkFailed"
			if r := createFailureReason(err); r == reasonNetworkPoolExhausted {
				reason = r
			}
			return failed(reason, fmt.Errorf("restart %q: %w", target, err))
		}
		if err := c.ensureUserNetworks(ctx, desired); err != nil {
			return failed("EnsureNetworkFailed", fmt.Errorf("restart %q: %w", target, err))
		}
		if err := c.startContainer(ctx, state.ID); err != nil {
			// EnsureNetwork just succeeded, so a Start failure here means
			// this specific container is broken (a container whose first
			// Start ever failed can be left with no network binding at
			// all, unrecoverable by retrying Start), not that the
			// network is missing again. Remove and recreate, the same
			// operation a redeploy already performs routinely.
			startErr := err
			if c.releasedErr != nil {
				// It could not be created again, so the container stays for the next try.
				return failed("StartFailed", fmt.Errorf("restart %q: %w (not recreated: %w)", target, startErr, c.releasedErr))
			}
			if err := c.removeContainer(ctx, state.ID); err != nil {
				return failed("StartFailed", fmt.Errorf("restart %q: start failed (%w) and the broken container could not be removed for recreation: %w", target, startErr, err))
			}
			if err := c.createAndStart(ctx, target, desired, released); err != nil {
				if len(released) > 0 && errors.Is(err, errSuperseded) {
					return replicaOutcome{reason: reasonSuperseded}, c.abortSuperseded(ctx, target, released)
				}
				reason := "CreateFailed"
				if isBuiltImageMissing(err) {
					reason = ReasonBuiltImageMissing
				}
				return failed(reason, fmt.Errorf("restart %q: start failed (%w), recreated instead: %w", target, startErr, err))
			}
			created = true
		}
		justDeployed = true
	}

	if !justDeployed {
		if held, restarts := c.dockerRestartLoop(ctx, target, state); held {
			return replicaOutcome{reason: reasonQuarantined}, errors.New(deploysafety.QuarantineMessage(target, restarts))
		}
		c.restartBackoff.observeRunning(target, time.Now())
		c.clearRepairDisabled(target)
		defers := c.defersReadiness(desired)
		if defers {
			if p, started, ok := c.trackedCandidate(ctx, target, state); ok {
				return c.resumeCandidate(ctx, target, state, desired, p, started)
			}
		}
		if out, done, err := c.checkUnsettled(ctx, target, state, desired); done {
			return out, err
		}
		if err := c.verifyRunningReady(ctx, state, desired); err != nil {
			var crash *readinessCrashError
			if defers && !errors.As(err, &crash) {
				if started, ok := c.adoptable(ctx, target, state, desired); ok {
					return c.deferCandidate(target, state, pendingCandidate{created: true, released: releasedIDs(c.releasedFromLabel(ctx, state)), firstSeen: started}), nil
				}
			}
			return replicaOutcome{reason: readinessReason(err, "RunningNotReady")}, err
		}
		if c.releasedErr != nil {
			// The saved attachments below may still wait for approval.
			return c.confirmedOutcome(ctx, target, state, desired, false)
		}
		// Re-ensured every steady-state pass, not just at create/restart:
		// a referenced database can start existing (or come back after
		// `docker network disconnect`) after this container already
		// converged, and there is no event that would otherwise trigger
		// a reconcile here.
		if desired.AppID != "" {
			if err := c.connectReferencedDatabases(ctx, desired, NetworkName(c.networkPrefix, desired.AppID)); err != nil {
				return replicaOutcome{reason: "DatabaseNetworkConnectFailed"}, err
			}
		}
		if err := c.attachUserNetworks(ctx, desired, *state); err != nil {
			return replicaOutcome{reason: "EnsureNetworkFailed"}, fmt.Errorf("%q: %w", target, err)
		}
		if err := c.connectExternalNetworks(ctx, desired, target); err != nil {
			return replicaOutcome{reason: "DatabaseNetworkConnectFailed"}, err
		}
		c.sweepRestartPolicy(ctx, state, desired)
		return c.confirmedOutcome(ctx, target, state, desired, false)
	}

	// Re-inspect: Docker only reports port bindings once a container is
	// actually running, not at create time.
	state, err = c.runtime.InspectByName(ctx, target)
	if err != nil {
		return replicaOutcome{reason: "InspectFailed"}, fmt.Errorf("re-inspect %q after start: %w", target, err)
	}
	if state == nil {
		return replicaOutcome{reason: "VanishedAfterStart"}, fmt.Errorf("%q not found immediately after starting it", target)
	}
	if c.releasedErr == nil && pinnedPortUnbound(state, desired) {
		_ = c.stopContainer(ctx, state.ID)
		_ = c.removeContainer(ctx, state.ID)
		cause := fmt.Errorf("%q started without publishing pinned host port %d", target, *desired.HostPort)
		return replicaOutcome{reason: reasonPinnedPortUnbound}, c.abortHandoff(ctx, target, released, cause)
	}

	woke := created && c.classifyCreate(ctx, state, desired)
	if woke {
		ctx = quietWake(ctx)
	}

	// Runs once per deploy, only against the primary replica (index 0):
	// see this method's own "created is narrower than justDeployed"
	// comment above for why a genuinely new container is the trigger, and
	// runPreDeployHook's own doc comment for why index 0 alone runs it
	// (a migration must not run once per replica). Sequenced before
	// waitReady deliberately: an app whose readiness depends on schema a
	// migration hasn't applied yet would otherwise never pass its own
	// readiness probe.
	if created && index == 0 {
		var err error
		if woke {
			err = c.savePreDeployRun(ctx, state, desired, store.PreDeploySkipped)
		} else {
			err = c.runPreDeployHook(ctx, state, desired)
		}
		c.preDeployPending = err != nil
		if err != nil {
			// A failing pre-deploy hook must block cutover, so this
			// container never becomes the one a later reconcile pass (or
			// internal/reconcile/ingress's own, independent
			// ContainerName-based lookup) treats as this service's live
			// target: remove it rather than leave it running to be picked
			// up. Best-effort: if cleanup itself fails, the broken
			// container survives, but Reconcile still reports failure
			// (this method's own error return) so it's never mistaken for
			// a healthy deploy.
			// The pass itself may be what was cut off, so cleanup gets its own time.
			cctx, cancel := c.hookCleanupContext(ctx)
			defer cancel()
			_ = c.stopContainer(cctx, state.ID)
			_ = c.removeContainer(cctx, state.ID)
			hookErr := fmt.Errorf("pre-deploy hook: %w", err)
			// Fails the attempt now; a later retry pass must not leave it reading as succeeded.
			c.recordRolloutFailure(cctx, desired, hookErr)
			aborted := c.abortHandoff(cctx, target, released, hookErr)
			c.noteHookBackoff(target, hookErr)
			return replicaOutcome{reason: reasonPreDeployFailed}, aborted
		}
	}

	var readyErr error
	if desired.RunsToCompletion() {
		readyErr = c.awaitCompletion(ctx, state.Name, desired)
		var still *completionPending
		if errors.As(readyErr, &still) {
			return replicaOutcome{reason: still.reason}, still
		}
	} else if c.defersReadiness(desired) {
		c.noteImplicitReadiness(ctx, state.Name, desired, c.deployReadinessProbeFor(desired))
		now := time.Now()
		pending, err := c.probeCandidate(ctx, state, desired, c.startedAt(ctx, state, now))
		if pending {
			return c.deferCandidate(target, state, pendingCandidate{created: created, released: releasedIDs(released), firstSeen: now}), nil
		}
		readyErr = err
	} else {
		readyErr = c.waitReady(ctx, state, desired)
	}
	return c.readinessVerdict(ctx, target, state, desired, created, released, readyErr)
}

// repairDrift removes a container whose create-time settings no longer match desired, so the caller creates it anew.
// It returns the container that is left, nil once removed.
func (c *Controller) repairDrift(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService) (*docker.ContainerState, replicaOutcome, error) {
	if pinnedPortUnbound(state, desired) {
		if out, err := c.holdRepair(ctx, target, desired, healConfigDrift, "recreate it to bind its pinned host port"); err != nil {
			return state, out, err
		}
		if err := c.removeContainer(ctx, state.ID); err != nil {
			return state, replicaOutcome{reason: reasonPinnedPortUnbound}, fmt.Errorf("remove %q running without its pinned host port %d: %w", target, *desired.HostPort, err)
		}
		c.recordSelfHeal(ctx, healConfigDrift, "recreated "+target+" to bind its pinned host port")
		state = nil
	}

	if c.meshBindStale(ctx, state, desired) {
		if out, err := c.holdRepair(ctx, target, desired, healConfigDrift, "recreate it on the mesh address"); err != nil {
			return state, out, err
		}
		if err := c.removeContainer(ctx, state.ID); err != nil {
			return state, replicaOutcome{reason: "MeshBindRecreateFailed"}, fmt.Errorf("remove %q to republish its port on the mesh address: %w", target, err)
		}
		c.recordSelfHeal(ctx, healConfigDrift, "recreated "+target+" to republish its port on the mesh address")
		state = nil
	}

	if shmDrifted(state, desired) {
		if out, err := c.holdRepair(ctx, target, desired, healConfigDrift, "recreate it with the changed shm_size"); err != nil {
			return state, out, err
		}
		if err := c.removeContainer(ctx, state.ID); err != nil {
			return state, replicaOutcome{reason: reasonShmDriftRecreate}, fmt.Errorf("remove %q to apply its changed shm_size: %w", target, err)
		}
		c.recordSelfHeal(ctx, healConfigDrift, "recreated "+target+" to apply its changed shm_size")
		state = nil
	}

	if readOnlyRootfsDrifted(state, desired) {
		if out, err := c.holdRepair(ctx, target, desired, healConfigDrift, "recreate it with the changed read_only_rootfs"); err != nil {
			return state, out, err
		}
		if err := c.removeContainer(ctx, state.ID); err != nil {
			return state, replicaOutcome{reason: reasonReadOnlyRootfsDriftRecreate}, fmt.Errorf("remove %q to apply its changed security.read_only_rootfs: %w", target, err)
		}
		c.recordSelfHeal(ctx, healConfigDrift, "recreated "+target+" to apply its changed read_only_rootfs")
		state = nil
	}

	if runtimeOptionsDrifted(state, desired) && c.imageLocal(ctx, desired.Image) {
		if out, err := c.holdRepair(ctx, target, desired, healConfigDrift, "recreate it with the changed runtime options"); err != nil {
			return state, out, err
		}
		// Graceful stop first so a database flushes; a stop error still falls through to the forced remove.
		if state.Running {
			_ = c.stopContainer(ctx, state.ID)
		}
		if err := c.removeContainer(ctx, state.ID); err != nil {
			return state, replicaOutcome{reason: reasonRuntimeOptionsDriftRecreate}, fmt.Errorf("remove %q to apply its changed runtime options: %w", target, err)
		}
		c.recordSelfHeal(ctx, healConfigDrift, "recreated "+target+" to apply its changed runtime options")
		state = nil
	}

	meshIP, _ := c.meshBindIP(ctx, desired)
	streamPorts, _ := c.streamHostPorts(ctx, desired.Name) // a list error just skips this drift check
	if publishedPortDrifted(state, desired, meshIP) || publishedPortsDrifted(state, effectiveDesired(desired, streamPorts), streamPorts) {
		if out, err := c.holdRepair(ctx, target, desired, healConfigDrift, "recreate it to republish its changed port"); err != nil {
			return state, out, err
		}
		if err := c.removeContainer(ctx, state.ID); err != nil {
			return state, replicaOutcome{reason: reasonPortDriftRecreate}, fmt.Errorf("remove %q to republish its changed port or bind address: %w", target, err)
		}
		c.recordSelfHeal(ctx, healConfigDrift, "recreated "+target+" to republish its changed port or bind address")
		state = nil
	}

	if repaired, out, err := c.repairImageDrift(ctx, target, state, desired); err != nil {
		return state, out, err
	} else if repaired {
		state = nil
	}
	return state, replicaOutcome{}, nil
}

// readinessVerdict finishes a candidate once its readiness wait has an
// answer, whether the wait blocked or was spread over requeued runs.
func (c *Controller) readinessVerdict(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService, created bool, released []docker.ContainerState, readyErr error) (replicaOutcome, error) {
	woke := created && c.wokeReleased(ctx, state, desired)
	if woke {
		ctx = quietWake(ctx)
	}
	if err := readyErr; err != nil {
		if errors.Is(err, errSuperseded) {
			return replicaOutcome{reason: reasonSuperseded}, c.abortSuperseded(ctx, target, released)
		}
		reason := readinessReason(err, deploysafety.ReasonReadinessFailed)
		var crash *readinessCrashError
		if errors.As(err, &crash) {
			c.captureExit(ctx, desired, target, crash.exit, crash.verdict())
		}
		c.recordGate(ctx, desired, target, deploysafety.PhaseReadiness, deploysafety.StatusFailed, reason, err.Error())
		c.traceAbort(ctx, desired, target, reason, err)
		c.recordRolloutFailure(ctx, desired, err)
		c.markGateFailure(ctx, desired, reason)
		abortErr := c.abortHandoff(ctx, target, released, err)
		if created {
			c.setMark(ctx, "")
		}
		if c.retained != nil {
			if _, stopped, nerr := c.retained.NoteUnready(ctx, c.serviceName); nerr != nil {
				slog.Warn("reconcile: retained deploy failure bookkeeping failed", slog.String("service", c.serviceName), slog.String("error", nerr.Error()))
			} else if stopped {
				reason = reasonRetainedDeployStopped
				abortErr = fmt.Errorf("%w (retained deploy URL stopped after repeated readiness failures, resume it to retry)", abortErr)
			}
		}
		return replicaOutcome{reason: reason}, abortErr
	}
	if c.retained != nil {
		c.retained.NoteReady(c.serviceName)
	}
	c.recordGate(ctx, desired, target, deploysafety.PhaseReadiness, deploysafety.StatusPassed, "", "first readiness check passed")
	// A crash restart of a probed container already proved itself once, so it
	// only needs readiness, not another stability window of downtime.
	if err := c.stabilityGateForNew(ctx, state, desired, created); err != nil {
		reason := readinessReason(err, deploysafety.ReasonGateTimeout)
		c.traceAbort(ctx, desired, target, reason, err)
		// A steady-state crash is not a rollout: it must not fail an earlier, succeeded deploy.
		// A crash right after a wake is recorded, so auto-rollback can act on it.
		if created || c.recentlyWoken(ctx, desired) {
			c.recordRolloutFailure(ctx, desired, err)
			c.markGateFailure(ctx, desired, reason)
		}
		if crash := (*readinessCrashError)(nil); !created && errors.As(err, &crash) {
			c.captureExit(ctx, desired, target, crash.exit, crash.verdict())
		}
		if created {
			c.setMark(ctx, "")
		}
		return replicaOutcome{reason: reason}, c.abortHandoff(ctx, target, released, err)
	}
	c.clearHandoffFailed(target)
	if !woke {
		return c.confirmedOutcome(ctx, target, state, desired, true)
	}
	// A wake is not a deploy: no cutover, post-deploy hook or deploy metric follows.
	c.liveness.resetAll(c.serviceName, []string{target}, time.Now())
	out, err := c.confirmedOutcome(ctx, target, state, desired, false)
	out.woke = true
	return out, err
}

// confirmedOutcome is imageOutcome plus recording target's creation-time
// snapshot once the replica is proven ready.
func (c *Controller) confirmedOutcome(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService, justDeployed bool) (replicaOutcome, error) {
	out, err := c.imageOutcome(ctx, state, desired, justDeployed)
	if err == nil {
		c.confirmApplied(ctx, target, desired)
	}
	return out, err
}

// imageOutcome is a ready replica's final verdict: Ready only when it runs
// the content the deploy resolved to.
func (c *Controller) imageOutcome(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService, justDeployed bool) (replicaOutcome, error) {
	if err := c.verifyImage(ctx, state, desired); err != nil {
		var mismatch *imageMismatchError
		if errors.As(err, &mismatch) {
			c.recordRollout(ctx, desired, store.RolloutStateMismatch, mismatch.got)
			return replicaOutcome{reason: "ImageDigestMismatch"}, err
		}
		return replicaOutcome{reason: "ImageInspectFailed"}, err
	}
	c.unconfirmedMu.Lock()
	c.servingImageID = state.ImageID
	c.unconfirmedMu.Unlock()
	return replicaOutcome{justDeployed: justDeployed, imageID: state.ImageID}, nil
}

// readinessReason maps a readiness failure to its condition reason,
// falling back to fallback for anything that isn't a *readinessCrashError.
func readinessReason(err error, fallback string) string {
	var crash *readinessCrashError
	if errors.As(err, &crash) {
		return crash.verdict().Reason
	}
	var gate *gateError
	if errors.As(err, &gate) {
		return gate.reason
	}
	return fallback
}

// connectReferencedDatabases bridges every database desired references
// onto networkName, since a database container otherwise sits on
// Docker's default bridge with no route to this service's own network.
// Skipped once a mesh zone is configured (routed DNS instead, see
// DatabaseHost) and for a database whose container doesn't exist yet
// (next reconcile pass retries); safe to call every pass since
// NetworkConnect is idempotent.
func (c *Controller) connectReferencedDatabases(ctx context.Context, desired *store.DesiredService, networkName string) error {
	if c.meshZone != "" && c.meshDB == nil {
		return nil
	}
	names := make(map[string]bool, len(desired.DatabaseEnv)+1)
	for _, ref := range desired.DatabaseEnv {
		names[ref.Database] = true
	}
	if att := desired.DatabaseAttachment; att != nil {
		names[att.DatabaseName] = true
	}
	// Sorted so the pass and the combined error are deterministic.
	sorted := make([]string, 0, len(names))
	for dbName := range names {
		sorted = append(sorted, dbName)
	}
	slices.Sort(sorted)
	// One database failing must not keep the others from being connected.
	var errs []error
	for _, dbName := range sorted {
		if err := c.connectReferencedDatabase(ctx, desired, networkName, dbName); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *Controller) connectReferencedDatabase(ctx context.Context, desired *store.DesiredService, networkName, dbName string) error {
	allowed, why, err := c.databaseScopeAllows(ctx, desired, dbName)
	if err != nil {
		return err
	}
	if !allowed {
		return c.enforceDatabaseScope(ctx, networkName, dbName, why)
	}
	if c.crossNodeDatabaseName(ctx, desired.NodeID, dbName) {
		return nil
	}
	containerName := database.ContainerName(dbName)
	state, err := c.runtime.InspectByName(ctx, containerName)
	if err != nil {
		return fmt.Errorf("inspect database %q before network connect: %w", dbName, err)
	}
	if state == nil {
		return nil
	}
	if err := c.runtime.NetworkConnect(ctx, networkName, containerName); err != nil {
		return fmt.Errorf("connect database %q to network %q: %w", dbName, networkName, err)
	}
	return nil
}

// ensureAppNetwork makes sure desired.AppID's per-app Docker network
// exists, a no-op for a service with no AppID. Called from both
// createAndStart and ensureReplicaRunning's restart path: EnsureNetwork
// is itself idempotent (docker.Runtime's own contract), so calling it
// again for an already-existing network is cheap and safe.
func (c *Controller) ensureAppNetwork(ctx context.Context, desired *store.DesiredService) error {
	if desired.AppID == "" {
		return nil
	}
	networkName := NetworkName(c.networkPrefix, desired.AppID)
	if le, ok := c.runtime.(docker.LabeledNetworkEnsurer); ok && c.instanceID != "" {
		if _, err := le.EnsureLabeledNetwork(ctx, networkName, map[string]string{appspec.InstanceLabelKey: c.instanceID}); err != nil {
			return fmt.Errorf("ensure network %q: %w", networkName, err)
		}
		return nil
	}
	if _, err := c.runtime.EnsureNetwork(ctx, networkName); err != nil {
		return fmt.Errorf("ensure network %q: %w", networkName, err)
	}
	return nil
}

func (c *Controller) createAndStart(ctx context.Context, name string, desired *store.DesiredService, released []docker.ContainerState) error {
	if c.releasedErr != nil {
		return c.releasedErr
	}
	if err := c.builtImageGone(ctx, desired); err != nil {
		return err
	}
	tr := c.tracer(ctx, desired)
	c.traceDependenciesMet(ctx, tr, desired)
	cfgSpan := tr.Begin(ctx, deploytrace.StepConfigValidate, "resolving env and container config")
	ctx, err := c.captureReleased(ctx, desired)
	if err != nil {
		cfgSpan.Fail(ctx, "ReleasedSettingsFailed", err)
		return err
	}
	env, err := c.resolveEnv(ctx, desired)
	if err != nil {
		cfgSpan.Fail(ctx, "EnvResolveFailed", err)
		return fmt.Errorf("resolve env: %w", err)
	}
	cfgSpan.Done(ctx, configDetail(desired, env))

	for _, v := range desired.Volumes {
		if err := traceStep(ctx, tr, deploytrace.StepEnsureVolume, deploytrace.StepEnsureVolume+"."+v.Name, "ensuring volume "+v.Name,
			func() error { return docker.EnsureVolumeFor(ctx, c.runtime, v.Name, volumeOwnerFor(desired, v)) }, "EnsureVolumeFailed", v.Name+" mounted at "+v.ContainerPath); err != nil {
			return fmt.Errorf("ensure volume %q: %w", v.Name, err)
		}
	}

	var shareMounts []docker.VolumeMount
	if c.shares != nil {
		if err := traceStep(ctx, tr, deploytrace.StepEnsureVolume, deploytrace.StepEnsureVolume+".shares", "mounting network shares",
			func() (err error) { shareMounts, err = c.ensureShares(ctx, desired); return err }, "EnsureShareFailed", "network shares mounted"); err != nil {
			return err
		}
	}

	if err := c.refuseRemotePublishedPorts(desired); err != nil {
		return err
	}
	if err := c.refuseRemoteNoNewPrivilegesOff(desired); err != nil {
		return err
	}
	if err := c.ensureUserNetworks(ctx, desired); err != nil {
		return fmt.Errorf("create %q: %w", name, err)
	}
	streamHosts, err := c.streamHostPorts(ctx, desired.Name)
	if err != nil {
		return fmt.Errorf("app streams: %w", err)
	}
	spec, err := toContainerSpec(name, effectiveDesired(desired, streamHosts))
	if err != nil {
		return fmt.Errorf("container spec: %w", err)
	}
	if err := c.fillPromptedArgs(ctx, &spec); err != nil {
		argSpan := tr.Begin(ctx, deploytrace.StepConfigValidate, "filling prompted command values")
		err = fmt.Errorf("%w: redeploy and fill the install prompt again", err)
		argSpan.Fail(ctx, "PromptedValueMissing", err)
		return err
	}
	spec.Volumes = append(spec.Volumes, shareMounts...)
	spec.RestartPolicy = c.restartPolicyFor(ctx, desired)
	c.applyMeshBind(ctx, desired, &spec)
	if err := c.applyDockerAPI(desired, &spec); err != nil {
		return err
	}
	if err := c.applyWorkloadIdentity(ctx, desired, &spec); err != nil {
		return err
	}
	if err := c.applyHostGrants(ctx, desired, &spec); err != nil {
		return err
	}
	if spec.NetworkMode != "" && desired.Runtime != nil && len(desired.Runtime.Networks) > 0 {
		return fmt.Errorf("create %q: networks cannot be combined with network mode %q", name, spec.NetworkMode)
	}
	streamPorts, err := c.streamPortBindings(ctx, desired.Name)
	if err != nil {
		return fmt.Errorf("app streams: %w", err)
	}
	spec.Ports = appendStreamPorts(spec.Ports, streamPorts)
	spec.Env = env
	if spec.Files, err = c.resolveFiles(ctx, desired, env); err != nil {
		return fmt.Errorf("resolve files: %w", err)
	}
	resolved := c.resolvedFingerprint(env, spec.Files)
	c.holdResolved(name, resolved)
	c.recordCreated(name, resolved)
	if c.instanceID != "" {
		spec.Labels = mergeLabel(spec.Labels, appspec.InstanceLabelKey, c.instanceID)
	}
	spec.Labels = mergeLabel(spec.Labels, appspec.AppLabelKey, appLabelValue(desired))
	if c.retained != nil && c.retained.IsRetained(ctx, c.serviceName) {
		spec.Labels = mergeLabel(spec.Labels, appspec.DeployURLLabelKey, "1")
	}
	if desired.Incarnation != "" {
		spec.Labels = mergeLabel(spec.Labels, appspec.IncarnationLabelKey, desired.Incarnation)
	}
	if prev := c.supersededRelease(ctx, name); prev != "" {
		spec.Labels = mergeLabel(spec.Labels, appspec.SupersedesLabelKey, prev)
	}
	if len(released) > 0 {
		// Survives a control plane restart so the stopped previous release can still be restored.
		spec.Labels = mergeLabel(spec.Labels, releasedLabelKey, releasedLabelValue(released))
	}
	if hash := c.preDeployLabel(name, desired); hash != "" {
		spec.Labels = mergeLabel(spec.Labels, preDeployLabelKey, hash)
	}
	auth, err := c.registryAuthForService(ctx, desired)
	if err != nil {
		return fmt.Errorf("resolve registry credential: %w", err)
	}
	spec.RegistryAuth = auth
	traceRegistryAuth(ctx, tr, desired, spec.RegistryAuth)
	if mesh := c.meshDNSFor(desired.NodeID); len(mesh) > 0 {
		spec.DNS = prependMeshDNS(mesh, spec.DNS)
		// The mesh resolvers count against the resolver limit; user entries beyond it are dropped.
		if limit := appspec.RuntimeDNSMax(); len(spec.DNS) > limit {
			slog.Warn("application: resolver limit reached, dropping user resolvers", slog.String("service", desired.Name), slog.Any("dropped", spec.DNS[limit:]))
			spec.DNS = spec.DNS[:limit]
		}
	}
	// The pull runs beside the network and mesh setup below instead of after it.
	waitPrePull := c.startPrePull(ctx, spec)
	defer waitPrePull()
	meshHosts, err := c.databaseExtraHosts(ctx, desired)
	if err != nil {
		return fmt.Errorf("database mesh hosts: %w", err)
	}
	spec.ExtraHosts = append(meshHosts, spec.ExtraHosts...)
	if err := traceStep(ctx, tr, deploytrace.StepEnsureNetwork, deploytrace.StepEnsureNetwork, "ensuring app network",
		func() error { return c.ensureAppNetwork(ctx, desired) }, "EnsureNetworkFailed", networkTraceLabel(c.networkPrefix, desired)); err != nil {
		return err
	}
	if desired.AppID != "" && spec.NetworkMode != "host" {
		spec.Network = &docker.NetworkAttachment{Name: NetworkName(c.networkPrefix, desired.AppID), Alias: serviceAlias(desired), Aliases: desired.InternalDNSNames}
		if err := c.connectReferencedDatabases(ctx, desired, NetworkName(c.networkPrefix, desired.AppID)); err != nil {
			return err
		}
	}

	ct := c.newCreateTrace(ctx, desired, name)
	if ct != nil {
		spec.OnPull = ct.onPull
	}
	waitPrePull()
	// After the fingerprint, which must not see these, and late: an image deploy saves its history row after desired state.
	spec.Env = c.withSystemEnv(ctx, desired, desired.Image, spec.Env)
	if err := c.applySecretFiles(desired, &spec); err != nil {
		return fmt.Errorf("create %q: %w", name, err)
	}
	if !c.mayCreate(ctx, desired) {
		return fmt.Errorf("create %q: %w", name, errSuperseded)
	}
	snap, err := c.releaseSnapshot(ctx, name, desired)
	if err != nil {
		return fmt.Errorf("create %q: keep released settings: %w", name, err)
	}
	stopWatch := c.watchLifecycle(ctx, tr, name, c.effectiveReadyBudget(desired))
	id, err := c.createContainer(ctx, spec)
	ct.created(id, err)
	if err != nil {
		stopWatch()
		return fmt.Errorf("create %q: %w", name, err)
	}
	if err := c.traceImageInspect(ctx, tr, desired.Image); err != nil {
		stopWatch()
		_ = c.removeContainer(ctx, id)
		return fmt.Errorf("create %q: %w", name, err)
	}
	// Before the start, so a pass that ends right after it leaves proof that the command never ran.
	if err := c.savePreDeployRun(ctx, &docker.ContainerState{ID: id, Name: name, Labels: spec.Labels}, desired, store.PreDeployPending); err != nil {
		stopWatch()
		_ = c.removeContainer(ctx, id)
		return fmt.Errorf("create %q: %w", name, err)
	}
	// Create pulls the image, so a move or a stop may have landed since the check above.
	if !c.mayCreate(ctx, desired) {
		stopWatch()
		if rerr := c.removeContainer(ctx, id); rerr != nil {
			slog.Warn("application: superseded container not removed", slog.String("container", name), slog.String("error", rerr.Error()))
		}
		return fmt.Errorf("start %q after create: %w", name, errSuperseded)
	}
	// Before the start, so the process never runs without its networks.
	if err := c.attachUserNetworks(ctx, desired, docker.ContainerState{ID: id, Name: name}); err != nil {
		stopWatch()
		_ = c.removeContainer(ctx, id)
		return fmt.Errorf("create %q: %w", name, err)
	}
	c.holdApplied(name, snap)
	startSpan := tr.Begin(ctx, deploytrace.StepContainerStart, "starting "+name)
	if err := c.startContainer(ctx, id); err != nil {
		// A container whose first start failed can be started again by Docker
		// without its port bindings, so it is never left behind to retry.
		startSpan.Fail(ctx, "StartFailed", err)
		stopWatch()
		_ = c.removeContainer(ctx, id)
		return fmt.Errorf("start %q after create: %w", name, err)
	}
	startSpan.Done(ctx, name+" is running")
	c.probeVolumeWrites(ctx, tr, name, id, spec.Volumes)
	if err := c.connectExternalNetworks(ctx, desired, name); err != nil {
		return err
	}
	return nil
}

// startPrePull begins pulling spec.Image on the node while the rest of the
// create path runs, and returns a wait that is safe to call more than once.
// Failures are ignored: Create pulls again and reports the real error.
func (c *Controller) startPrePull(ctx context.Context, spec docker.ContainerSpec) func() {
	noop := func() {}
	puller, ok := c.runtime.(docker.ImagePuller)
	// The local daemon keeps its traced pull in Create; only remote nodes gain from overlap.
	if _, local := c.runtime.(*docker.Client); local {
		return noop
	}
	// Username and password logins are not sent to agents, so those pulls stay with Create.
	if !ok || spec.Image == "" || (spec.RegistryAuth != nil && spec.RegistryAuth.Bearer == "") {
		return noop
	}
	auth := spec.RegistryAuth
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := puller.PullImage(ctx, spec.Image, auth); err != nil {
			slog.Debug("application: image pre-pull skipped", slog.String("image", spec.Image), slog.Any("error", err))
		}
	}()
	return func() { <-done }
}

// appendStreamPorts adds stream bindings, skipping one that an existing
// ephemeral loopback binding of the same port already provides. Two such
// bindings made Docker hand out the same host port twice and the start
// failed with "address already in use".
func appendStreamPorts(ports, streams []docker.PortBinding) []docker.PortBinding {
	norm := func(p string) string {
		if p == "" {
			return store.PortProtocolTCP
		}
		return p
	}
	for _, s := range streams {
		dup := false
		for _, p := range ports {
			if p.ContainerPort == s.ContainerPort && norm(p.Protocol) == norm(s.Protocol) && p.HostIP == s.HostIP && p.HostPort == 0 {
				dup = true
				break
			}
		}
		if !dup {
			ports = append(ports, s)
		}
	}
	return ports
}

// streamPortBindings returns one extra docker.PortBinding per raw TCP
// stream (store.AppStream) targeting serviceName, for createAndStart to
// append to the container spec's main Ports entry. HostPort is left 0
// (an ephemeral port): s.HostPort is what Caddy's own layer4 listener
// binds instead (internal/reconcile/ingress's dialForStreamPort), so
// publishing straight to it here would race Caddy for the same port.
// HostIP is pinned to loopback, reachable only from this same host.
func (c *Controller) streamPortBindings(ctx context.Context, serviceName string) ([]docker.PortBinding, error) {
	streams, err := c.store.ListAppStreamsForService(ctx, serviceName)
	if err != nil {
		return nil, fmt.Errorf("list app streams for %q: %w", serviceName, err)
	}
	if len(streams) == 0 {
		return nil, nil
	}
	bindings := make([]docker.PortBinding, 0, len(streams))
	for _, s := range streams {
		bindings = append(bindings, docker.PortBinding{
			ContainerPort: s.ContainerPort,
			HostIP:        "127.0.0.1",
			Protocol:      s.Protocol,
		})
	}
	return bindings, nil
}

// resolveEnv merges desired.Env's literal values with each of
// desired.SecretEnv's names, decrypted via the configured
// SecretResolver. This is the only place in this controller a secret's.
func (c *Controller) resolveEnv(ctx context.Context, desired *store.DesiredService) (map[string]string, error) {
	shares := desired.ProjectID != "" && desired.Labels[appspec.NoSharedEnvLabel] == ""
	hasProjectEnv := shares && c.projectEnv != nil
	hasOrgEnv := shares && c.orgEnv != nil
	hasEnvironmentEnv := desired.EnvironmentID != "" && c.environmentEnv != nil
	hasAppIntegrations := c.appIntegrations != nil
	hasBucketBindings := c.bucketBindings != nil
	hasDatabaseEnv := len(desired.DatabaseEnv) > 0 || desired.DatabaseAttachment != nil
	if len(desired.SecretEnv) == 0 && len(desired.VaultEnv) == 0 && desired.StorageTargetID == "" && !hasProjectEnv && !hasOrgEnv && !hasEnvironmentEnv && !hasAppIntegrations && !hasBucketBindings && !hasDatabaseEnv && c.modelAttachments == nil && c.appEmailEnv == nil && c.brokerSrc == nil && releasedViewOf(ctx) == nil && !hasAppRefs(desired.Env) {
		return desired.Env, nil
	}

	env := make(map[string]string, len(desired.Env)+len(desired.SecretEnv))
	noSharedDatabase := desired.Labels[appspec.NoSharedDatabaseEnvLabel] != ""

	orgVars, err := c.tierEnv(ctx, store.ReleasedTierOrganization, hasOrgEnv, func() (map[string]string, error) {
		return c.orgEnv.ListOrganizationEnvVarsForProject(ctx, desired.ProjectID)
	})
	if err != nil {
		return nil, fmt.Errorf("resolve organization env vars: %w", err)
	}
	for k, v := range orgVars {
		if noSharedDatabase && appspec.IsDatabaseEnv(k, v) {
			continue
		}
		env[k] = v
	}

	projectVars, err := c.tierEnv(ctx, store.ReleasedTierProject, hasProjectEnv, func() (map[string]string, error) {
		return c.projectEnv.ListProjectEnvVars(ctx, desired.ProjectID)
	})
	if err != nil {
		return nil, fmt.Errorf("resolve project env vars: %w", err)
	}
	for k, v := range projectVars {
		if noSharedDatabase && appspec.IsDatabaseEnv(k, v) {
			continue
		}
		env[k] = v
	}

	environmentVars, err := c.tierEnv(ctx, store.ReleasedTierEnvironment, hasEnvironmentEnv, func() (map[string]string, error) {
		return c.environmentEnv.ListEnvironmentEnvVars(ctx, desired.EnvironmentID)
	})
	if err != nil {
		return nil, fmt.Errorf("resolve environment env vars: %w", err)
	}
	maps.Copy(env, environmentVars)

	integrationVars, err := c.tierEnv(ctx, store.ReleasedTierIntegrations, hasAppIntegrations, func() (map[string]string, error) {
		return c.resolveIntegrationEnv(ctx)
	})
	if err != nil {
		return nil, fmt.Errorf("resolve integration env: %w", err)
	}
	maps.Copy(env, integrationVars)

	// Before the app's own env, so a name the app sets itself wins.
	if c.appEmailEnv != nil {
		emailEnv, err := c.resolveEmailEnv(ctx)
		if err != nil {
			return nil, fmt.Errorf("resolve email env: %w", err)
		}
		for k, v := range c.platformEnv(ctx, emailEnv) {
			env[k] = v
		}
	}

	brokerVars, err := c.brokerEnv(ctx)
	if err != nil {
		return nil, err
	}
	for k, v := range desired.Env {
		env[k] = v
	}
	if err := c.expandAppRefs(ctx, desired, env, orgVars, projectVars, environmentVars); err != nil {
		return nil, fmt.Errorf("resolve app references: %w", err)
	}

	if len(desired.SecretEnv) > 0 {
		if err := c.refuseReservedSecretOwner(); err != nil {
			return nil, err
		}
		if err := c.refuseDatabaseSecretOwner(ctx); err != nil {
			return nil, err
		}
		if c.secretResolver == nil {
			return nil, fmt.Errorf("service declares %d secret-backed env var(s) but no secret resolver is configured", len(desired.SecretEnv))
		}
		for _, ref := range desired.SecretEnv {
			key := ref.Name
			exists, err := c.secretResolver.Exists(ctx, c.serviceName, key)
			if err != nil {
				return nil, fmt.Errorf("check secret %q: %w", key, err)
			}
			if !exists {
				if ref.Required {
					return nil, &requiredSecretError{name: key}
				}
				// Moved to a shared secret since desired was read: the shared values above are older than the move.
				if next, err := c.withoutMovedSecret(ctx, desired, key); err != nil {
					return nil, err
				} else if next != nil {
					return c.resolveEnv(ctx, next)
				}
				continue
			}
			value, err := c.secretResolver.Resolve(ctx, c.serviceName, key)
			if err != nil {
				return nil, fmt.Errorf("resolve secret %q: %w", key, err)
			}
			env[key] = value
		}
	}

	if len(desired.VaultEnv) > 0 {
		vaultEnvVars, err := c.resolveVaultEnv(ctx, desired.EnvironmentID, desired.VaultEnv)
		if err != nil {
			return nil, &secretResolveError{err: fmt.Errorf("resolve vault env: %w", err)}
		}
		for k, v := range vaultEnvVars {
			secretmask.Label(secretmask.RefNamespace(c.serviceName), k, v)
			env[k] = v
		}
	}

	if desired.StorageTargetID != "" {
		storageEnv, err := c.resolveStorageEnv(ctx, desired.StorageTargetID)
		if err != nil {
			return nil, fmt.Errorf("resolve storage target env: %w", err)
		}
		for k, v := range storageEnv {
			env[k] = v
		}
	}

	if hasBucketBindings {
		bucketEnv, err := c.resolveBucketEnv(ctx, desired.NodeID)
		if err != nil {
			return nil, fmt.Errorf("resolve bucket env: %w", err)
		}
		for k, v := range bucketEnv {
			env[k] = v
		}
	}

	if c.modelAttachments != nil {
		modelEnv, err := c.resolveModelEnv(liveSecrets(ctx))
		if err != nil {
			return nil, fmt.Errorf("resolve model env: %w", err)
		}
		for k, v := range c.platformEnv(ctx, modelEnv) {
			env[k] = v
		}
	}

	if hasDatabaseEnv {
		databaseEnv, err := c.resolveDatabaseEnv(ctx, desired)
		if err != nil {
			return nil, fmt.Errorf("resolve database env: %w", err)
		}
		for k, v := range databaseEnv {
			env[k] = v
		}
	}

	if err := c.dropBrokeredSecrets(ctx, env, desired); err != nil {
		return nil, err
	}
	for k, v := range brokerVars {
		env[k] = v
	}

	return env, nil
}

// resolveIntegrationEnv resolves every internal/integrations catalog
// entry attached to this service into its declared env vars. A field
// with no stored value falls back to its catalog Default (if any)
// rather than failing the reconcile: unlike SecretEnv/VaultEnv, an
// attached integration missing an optional field is a normal, expected
// state, not a misconfiguration. A field with no secret resolver
// configured and no Default is silently skipped, the same "everything
// except secret resolution still works" shape sharedenv.Resolver's own
// nil-secretsManager case already establishes.
func (c *Controller) resolveIntegrationEnv(ctx context.Context) (map[string]string, error) {
	attached, err := c.appIntegrations.ListAppIntegrationsForService(ctx, c.serviceName)
	if err != nil {
		return nil, fmt.Errorf("list attached integrations: %w", err)
	}
	if len(attached) == 0 {
		return nil, nil
	}

	env := make(map[string]string)
	for _, row := range attached {
		def, ok := integrations.Get(row.IntegrationKey)
		if !ok {
			continue
		}
		namespace := store.AppIntegrationSecretsKey(c.serviceName, row.IntegrationKey)
		for _, field := range def.EnvVars {
			value, ok, err := c.resolveIntegrationField(ctx, namespace, field)
			if err != nil {
				return nil, fmt.Errorf("resolve integration %q field %q: %w", row.IntegrationKey, field.Name, err)
			}
			if ok {
				env[field.Name] = value
			}
		}
	}
	return env, nil
}

// resolveIntegrationField resolves one integration env var: a stored
// value under namespace wins, otherwise field.Default (if set), else
// ok=false so the caller leaves it unset entirely.
func (c *Controller) resolveIntegrationField(ctx context.Context, namespace string, field integrations.EnvVar) (string, bool, error) {
	if c.secretResolver != nil {
		exists, err := c.secretResolver.Exists(ctx, namespace, field.Name)
		if err != nil {
			return "", false, err
		}
		if exists {
			value, err := c.secretResolver.Resolve(ctx, namespace, field.Name)
			if err != nil {
				return "", false, err
			}
			return value, true, nil
		}
	}
	if field.Default != "" {
		return field.Default, true, nil
	}
	return "", false, nil
}

// resolveVaultEnv resolves every entry in vaultEnv against a live read to
// the platform's configured external Vault instance. Fails loudly (no
// entry is silently skipped or left empty) if Vault isn't configured,
// isn't enabled, or a read fails for any reason, e.g. unreachable: a
// container must never start with a Vault-sourced variable silently
// missing its value.
func (c *Controller) resolveVaultEnv(ctx context.Context, envID string, all map[string]store.VaultEnvRef) (map[string]string, error) {
	vaultEnv := make(map[string]store.VaultEnvRef, len(all))
	refEnv := make(map[string]store.VaultEnvRef)
	for k, ref := range all {
		if ref.Conn != "" {
			refEnv[k] = ref
		} else {
			vaultEnv[k] = ref
		}
	}
	out, err := c.resolveSecretRefEnv(ctx, envID, refEnv)
	if err != nil {
		return nil, err
	}
	if len(vaultEnv) == 0 {
		return out, nil
	}
	if err := c.checkLegacyVaultPaths(ctx, vaultEnv); err != nil {
		return nil, err
	}
	legacy, err := c.resolveLegacyVaultEnv(ctx, vaultEnv)
	if err != nil {
		return nil, err
	}
	for k, v := range legacy {
		out[k] = v
	}
	return out, nil
}

// resolveSecretRefEnv reads each secret:// reference through the connection
// resolver at create time. Any failure blocks the container: the error names
// the reference, never the value, and the value is registered for masking.
func (c *Controller) resolveSecretRefEnv(ctx context.Context, envID string, refs map[string]store.VaultEnvRef) (map[string]string, error) {
	out := make(map[string]string, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	var src SecretSources
	if c.secretSources != nil {
		src = c.secretSources()
	}
	if src == nil {
		return nil, fmt.Errorf("service declares %d secret reference(s) but no secret connections are configured on this control plane", len(refs))
	}
	keys := make([]string, 0, len(refs))
	for k := range refs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, envVar := range keys {
		r := refs[envVar]
		g, guarded := src.(SecretRefGuard)
		if guarded {
			if err := g.CheckRef(ctx, envID, r.Conn, r.Path); err != nil {
				return nil, fmt.Errorf("env var %q (secret reference %s): %w", envVar, r.SecretRef(), err)
			}
		}
		if r.Unvetted {
			if !guarded {
				return nil, fmt.Errorf("env var %q (secret reference %s): reference was not set through the API and cannot be vetted", envVar, r.SecretRef())
			}
			if err := g.CheckUnvettedRef(ctx, envID, r.Conn, r.Path); err != nil {
				return nil, fmt.Errorf("env var %q (secret reference %s): %w", envVar, r.SecretRef(), err)
			}
		}
		val, err := src.ResolveRef(ctx, r.Conn, r.Path, r.Key, r.Version)
		if err != nil {
			return nil, fmt.Errorf("env var %q (secret reference %s): %w", envVar, r.SecretRef(), err)
		}
		secretmask.AddOwned(secretmask.RefNamespace(envID), val)
		out[envVar] = val
	}
	return out, nil
}

// checkLegacyVaultPaths refuses an unvetted legacy path (written by a deploy) outside the allowed
// prefixes before the platform credential reads it. Paths stored through a gated write stay working.
func (c *Controller) checkLegacyVaultPaths(ctx context.Context, vaultEnv map[string]store.VaultEnvRef) error {
	var prefixes []string
	if c.legacyVaultPrefixes != nil {
		prefixes = c.legacyVaultPrefixes(ctx)
	}
	for envVar, ref := range vaultEnv {
		if !ref.Unvetted || vault.LegacyPathAllowed(ref.Path, prefixes) {
			continue
		}
		c.recordLegacyVaultRefusal(envVar)
		return fmt.Errorf("env var %q (vault path %q): outside vault.legacy_allowed_prefixes, ask root to approve the prefix", envVar, ref.Path)
	}
	return nil
}

// resolveLegacyVaultEnv is the original single-Vault path for { vault: ... }.
func (c *Controller) resolveLegacyVaultEnv(ctx context.Context, vaultEnv map[string]store.VaultEnvRef) (map[string]string, error) {
	if c.vaultSettings == nil || c.vaultResolver == nil || c.secretResolver == nil {
		return nil, fmt.Errorf("service declares %d vault-backed env var(s) but vault is not configured on this control plane", len(vaultEnv))
	}

	settings, err := c.vaultSettings.GetVaultSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("get vault settings: %w", err)
	}
	if !settings.Enabled {
		return nil, fmt.Errorf("service declares %d vault-backed env var(s) but vault is not enabled on this control plane", len(vaultEnv))
	}

	credential, err := c.secretResolver.Resolve(ctx, store.VaultSecretsKey(), store.VaultCredentialEnvKey)
	if err != nil {
		return nil, fmt.Errorf("resolve vault credential: %w", err)
	}

	now := time.Now()
	var previous string
	if !settings.PreviousExpiresAt.IsZero() && now.Before(settings.PreviousExpiresAt) {
		previous, _ = c.secretResolver.Resolve(ctx, store.VaultSecretsKey(), store.VaultCredentialEnvKey+secretrotation.PreviousSuffix)
	}

	env := make(map[string]string, len(vaultEnv))
	for envVar, ref := range vaultEnv {
		value, err := vault.ResolveWithGrace(now, settings.PreviousExpiresAt, credential, previous, func(cred string) (string, error) {
			return c.vaultResolver.Resolve(ctx, settings, cred, ref.Path, ref.Key)
		})
		if err != nil {
			return nil, fmt.Errorf("env var %q (vault path %q, key %q): %w", envVar, ref.Path, ref.Key, err)
		}
		env[envVar] = value
	}
	return env, nil
}

// resolveDatabaseEnv resolves every entry in desired.DatabaseEnv plus
// desired.DatabaseAttachment (if set) into real connection values,
// against a managed database's actual desired state (host/port/engine)
// and its real credentials (internal/secrets, the same per-database
// keying cmd/levelrail's postgresCredentialsFor and its siblings already
// establish). See resolveDatabaseField for the per-field resolution
// rules.
func (c *Controller) resolveDatabaseEnv(ctx context.Context, desired *store.DesiredService) (map[string]string, error) {
	if c.databases == nil {
		return nil, fmt.Errorf("service declares a database-backed env var but no database store is configured")
	}

	env := make(map[string]string, len(desired.DatabaseEnv)+1)
	for envVar, ref := range desired.DatabaseEnv {
		value, err := c.resolveEnvRef(ctx, desired, ref.Database, ref.Field, ref.Instance)
		if err == nil && ref.Login != "" {
			value, err = c.asLinkLogin(ctx, ref, value)
		}
		if err != nil {
			return nil, fmt.Errorf("env var %q: %w", envVar, err)
		}
		env[envVar] = value
	}

	if att := desired.DatabaseAttachment; att != nil {
		value, err := c.resolveEnvRef(ctx, desired, att.DatabaseName, att.Field, att.InstanceID)
		if err != nil {
			return nil, fmt.Errorf("database attachment (env var %q): %w", att.EnvVar, err)
		}
		env[att.EnvVar] = value
	}

	return env, nil
}

// DatabaseHost returns the host name resolveDatabaseField resolves
// dbName to: its mesh DNS name (<dbName>.<zone>) when zone is non-empty,
// otherwise its Docker container name (database.ContainerName).
// Exported so internal/api can preview a connection's resolved host
// (GET /api/v1/apps/{name}/connections) without duplicating this
// package's own host-selection logic, the single source of truth
// resolveDatabaseField itself defers to.
func DatabaseHost(dbName, zone string) string {
	if zone != "" {
		return strings.ToLower(dbName) + "." + zone
	}
	return database.ContainerName(dbName)
}

// resolveDatabaseField resolves one (database, field) pair to its real
// value. host is the referenced database's mesh DNS name
// (<dbName>.<zone>, see WithMeshZone) when mesh networking is
// configured, so a database on another node stays reachable exactly as
// CLAUDE.md section 4.6 requires ("Apps get stable internal DNS names
// that resolve across machines"); otherwise it falls back to the
// database's own container name (database.ContainerName, the same
// deterministic name internal/reconcile/database's own controller
// creates), reachable only via Docker's embedded DNS on that database's
// own node. port is the engine's standard port (database.ContainerPort);
// username is the database's own name, mirroring Postgres/MySQL/
// MongoDB's own "role/user equals database name" convention this
// platform's credential generators already establish (cmd/levelrail's
// postgresCredentialsFor and its siblings); password comes from the same
// internal/secrets storage those generators already write to
// (database.PasswordSecretKey).
func (c *Controller) resolveDatabaseField(ctx context.Context, appNodeID, dbName, field, instance string) (string, error) {
	ext, err := c.lookupExternal(ctx, dbName)
	if err != nil {
		return "", err
	}
	if ext != nil {
		return c.resolveExternalField(ctx, ext, field)
	}
	desiredDB, err := c.databases.GetDesiredDatabase(ctx, dbName)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return "", fmt.Errorf("references database %q, which does not exist", dbName)
	}
	if err != nil {
		return "", fmt.Errorf("get database %q: %w", dbName, err)
	}
	if err := c.checkMaskedCopy(ctx, dbName); err != nil {
		return "", err
	}
	if err := c.checkDatabaseRefBinding(ctx, dbName, instance, desiredDB); err != nil {
		return "", err
	}
	if !database.SupportsField(desiredDB.Engine, field) {
		return "", fmt.Errorf("field %q is not supported for %s databases", field, desiredDB.Engine)
	}

	host := DatabaseHost(dbName, c.meshZone)
	port, _ := database.ContainerPort(desiredDB.Engine) // ok already confirmed by SupportsField above
	ep, crossNode, err := c.crossNodeDatabase(ctx, appNodeID, desiredDB)
	if err != nil {
		return "", err
	}
	if c.meshDB != nil && !crossNode {
		host = database.ContainerName(dbName)
	}

	tlsEnabled, err := c.databaseTLSEnabled(ctx, dbName, desiredDB.Engine)
	if err != nil {
		return "", err
	}
	tlsPort, _ := database.TLSContainerPort(desiredDB.Engine)
	// Optional TLS keeps the plain port for url and port, and offers tls_port next to it.
	optionalTLS := tlsEnabled && c.databaseTLSOptional(ctx, dbName)
	if tlsEnabled && !optionalTLS && tlsPort != 0 {
		port = tlsPort
	}
	urlTLS := tlsEnabled && !optionalTLS
	if crossNode {
		host, port = ep.host, ep.port
	}

	// The pooler shares the database's namespace: same host, other port.
	// Cross-node apps use the pooler's own mesh port.
	pooled := database.PoolerActive(desiredDB)
	poolerPort := database.PoolerPort
	if crossNode {
		poolerPort = ep.poolerPort
		pooled = pooled && poolerPort != 0
	}
	switch field {
	case "host", "read_host":
		return host, nil
	case "port", "read_port":
		if pooled {
			return strconv.Itoa(poolerPort), nil
		}
		return strconv.Itoa(port), nil
	case "tls_port":
		if !tlsEnabled {
			return "", nil
		}
		return strconv.Itoa(tlsPort), nil
	case "tls_ca", "ca":
		if !tlsEnabled {
			return "", nil
		}
		return c.secretResolver.Resolve(ctx, dbName, database.TLSCertEnvKey)
	case "direct_url":
		return mongoDirectURL(desiredDB)(c.resolveDatabaseURL(ctx, dbName, desiredDB.Engine, host, port, urlTLS))
	case "database":
		return dbName, nil
	case "username":
		return dbName, nil
	case "password":
		return c.resolveDatabasePassword(ctx, dbName, desiredDB.Engine)
	case "url", "read_url":
		if pooled {
			// Client to pooler stays inside the namespace bridge, no TLS there.
			return mongoDirectURL(desiredDB)(c.resolveDatabaseURL(ctx, dbName, desiredDB.Engine, host, poolerPort, false))
		}
		return mongoDirectURL(desiredDB)(c.resolveDatabaseURL(ctx, dbName, desiredDB.Engine, host, port, urlTLS))
	default:
		return "", fmt.Errorf("unsupported database field %q", field)
	}
}

// databaseTLSEnabled reports whether dbName's managed database is
// currently reconciled with TLS (internal/reconcile/database's WithTLS):
// true exactly when database.SupportsTLS(engine) and the same TLS
// certificate cmd/levelrail's tlsMaterialFor persists has actually been
// generated, checked the same way resolveDatabasePassword already checks
// for a generated password, via SecretResolver against the shared
// per-database secrets keying database.TLSCertEnvKey establishes.
func (c *Controller) databaseTLSEnabled(ctx context.Context, dbName, engine string) (bool, error) {
	if !database.SupportsTLS(engine) || c.secretResolver == nil {
		return false, nil
	}
	exists, err := c.secretResolver.Exists(ctx, dbName, database.TLSCertEnvKey)
	if err != nil {
		return false, fmt.Errorf("check tls material for database %q: %w", dbName, err)
	}
	return exists, nil
}

// mongoDirectURL adds directConnection while a database runs as a replica set, so
// clients that cannot resolve its member name still connect.
func mongoDirectURL(db *store.DesiredDatabase) func(string, error) (string, error) {
	return func(u string, err error) (string, error) {
		if err != nil || db.Engine != store.EngineMongoDB || db.OplogTargetID == "" {
			return u, err
		}
		return u + "&directConnection=true", nil
	}
}

// databaseTLSOptional reports whether dbName serves TLS next to its plain port.
func (c *Controller) databaseTLSOptional(ctx context.Context, dbName string) bool {
	g, ok := c.databases.(interface {
		GetDatabaseTLSMode(ctx context.Context, database string) (string, error)
	})
	if !ok {
		return false
	}
	mode, err := g.GetDatabaseTLSMode(ctx, dbName)
	return err == nil && mode == store.DatabaseTLSModeOptional
}

func (c *Controller) resolveDatabasePassword(ctx context.Context, dbName, engine string) (string, error) {
	if database.SupportsRedisPassword(engine) {
		return c.resolveRedisPassword(ctx, dbName)
	}
	secretKey, ok := database.PasswordSecretKey(engine)
	if !ok {
		return "", fmt.Errorf("%s databases have no password", engine)
	}
	if c.secretResolver == nil {
		return "", fmt.Errorf("database %q needs a secret resolver to resolve its password but none is configured", dbName)
	}
	password, err := c.secretResolver.Resolve(ctx, dbName, secretKey)
	if err != nil {
		return "", fmt.Errorf("resolve password for database %q: %w", dbName, err)
	}
	return password, nil
}

// resolveRedisPassword is "" when the database was created without one, so apps reading
// REDIS_PASSWORD get an empty value instead of a failed deploy.
func (c *Controller) resolveRedisPassword(ctx context.Context, dbName string) (string, error) {
	if c.secretResolver == nil {
		return "", nil
	}
	exists, err := c.secretResolver.Exists(ctx, dbName, database.RedisPasswordEnvKey)
	if err != nil || !exists {
		return "", err
	}
	return c.secretResolver.Resolve(ctx, dbName, database.RedisPasswordEnvKey)
}

// resolveDatabaseURL builds a full connection URL. Redis, KeyDB, and
// Dragonfly all run passwordless (internal/reconcile/database's own
// package doc comment) and share the Redis wire protocol, so all three.
func (c *Controller) resolveDatabaseURL(ctx context.Context, dbName, engine, host string, port int, tlsEnabled bool) (string, error) {
	if store.IsRedisFamily(engine) {
		scheme := "redis"
		if tlsEnabled {
			scheme = "rediss"
		}
		pw := ""
		if database.SupportsRedisPassword(engine) {
			var err error
			if pw, err = c.resolveRedisPassword(ctx, dbName); err != nil {
				return "", err
			}
		}
		u := url.URL{Scheme: scheme, Host: fmt.Sprintf("%s:%d", host, port)}
		if pw != "" {
			u.User = url.UserPassword("", pw)
		}
		return u.String(), nil
	}
	if engine == store.EngineDynamoDB {
		return fmt.Sprintf("http://%s:%d", host, port), nil
	}
	if engine == store.EngineMemcached {
		// Memcached clients take a host:port server list, no scheme.
		return fmt.Sprintf("%s:%d", host, port), nil
	}
	if engine == store.EngineNATS {
		password, err := c.resolveDatabasePassword(ctx, dbName, engine)
		if err != nil {
			return "", err
		}
		scheme := "nats"
		if tlsEnabled {
			scheme = "tls"
		}
		u := url.URL{Scheme: scheme, User: url.UserPassword(dbName, password), Host: fmt.Sprintf("%s:%d", host, port)}
		return u.String(), nil
	}
	if engine == store.EngineRabbitMQ {
		password, err := c.resolveDatabasePassword(ctx, dbName, engine)
		if err != nil {
			return "", err
		}
		u := url.URL{Scheme: "amqp", User: url.UserPassword(dbName, password), Host: fmt.Sprintf("%s:%d", host, port)}
		return u.String(), nil
	}
	if store.IsSearchEngine(engine) {
		// The API key travels in its own variable (field "password"), not the URL.
		scheme := "http"
		if tlsEnabled {
			scheme = "https"
		}
		return fmt.Sprintf("%s://%s:%d", scheme, host, port), nil
	}
	password, err := c.resolveDatabasePassword(ctx, dbName, engine)
	if err != nil {
		return "", err
	}
	u := url.URL{
		Scheme: database.ClientScheme(engine),
		User:   url.UserPassword(dbName, password),
		Host:   fmt.Sprintf("%s:%d", host, port),
		Path:   "/" + dbName,
	}
	if engine == store.EngineDocumentDB {
		u.RawQuery = database.DocumentDBClientQuery
	} else if engine == store.EngineMongoDB {
		// The root user lives in admin, so the database in the path cannot be the auth source.
		u.RawQuery = "authSource=admin"
	} else if tlsEnabled && engine == store.EngineClickHouse {
		u.RawQuery = "secure=true"
	} else if tlsEnabled {
		q := url.Values{}
		q.Set("sslmode", "require")
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// resolveStorageEnv resolves targetID (store.DesiredService.StorageTargetID)
// into the S3_* env vars an app's container needs to talk to its
// attached bucket directly, with no AWS SDK config of its own required:
const (
	envKeyS3Endpoint  = "S3_ENDPOINT"
	envKeyS3Bucket    = "S3_BUCKET"
	envKeyS3Region    = "S3_REGION"
	envKeyS3AccessKey = "S3_ACCESS_KEY_ID"
	envKeyS3SecretKey = "S3_SECRET_ACCESS_KEY"
)

// StorageEnvKeys are every env var name resolveStorageEnv can inject,
// built from the same named constants that function assigns below so
// the two can never drift apart. The single source of truth for any
// caller needing to know these names ahead of time, e.g. internal/api's
// GET /api/v1/storage-env-keys, which lets the frontend warn an
// operator before attaching storage collides with one of their own env
// vars, instead of hardcoding a second copy of this list in TypeScript.
var StorageEnvKeys = []string{
	envKeyS3Endpoint,
	envKeyS3Bucket,
	envKeyS3Region,
	envKeyS3AccessKey,
	envKeyS3SecretKey,
}

// registryAuthForService returns the pull auth for desired: its attached credential, or when host
// matching is on, the oldest stored one for the image's registry host. A nil auth means anonymous.
func (c *Controller) registryAuthForService(ctx context.Context, desired *store.DesiredService) (*docker.RegistryAuth, error) {
	id := desired.RegistryCredentialID
	if id == "" {
		if desired.Labels[appspec.NoRegistryMatchLabel] != "" || c.registryCreds == nil || c.matchCredentialByHost == nil || !c.matchCredentialByHost(ctx) {
			return nil, nil
		}
		lookup, _ := c.registryCreds.(store.ProjectOrgLookup)
		if !store.RegistryHostMatchAllowed(ctx, lookup, desired.ProjectID) {
			return nil, nil
		}
		cred, err := c.registryCreds.GetRegistryCredentialByHost(ctx, docker.RegistryHost(desired.Image))
		if errors.Is(err, store.ErrRegistryCredentialNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("find registry credential for %q: %w", desired.Image, err)
		}
		id = cred.ID
	}
	return c.resolveRegistryAuth(ctx, id, desired.Image)
}

// resolveRegistryAuth resolves credentialID
// (store.DesiredService.RegistryCredentialID) into the docker.RegistryAuth
// ensureImage needs to pull a private image, the same
// store-row-plus-secrets-lookup shape resolveStorageEnv below uses.
func (c *Controller) resolveRegistryAuth(ctx context.Context, credentialID, image string) (*docker.RegistryAuth, error) {
	if c.pullTokens != nil && c.pullTokenActive != nil && c.pullTokenActive() {
		// Token mode rejects the stored htpasswd login, so the built-in host gets a pull-only bearer.
		tok, ok, err := c.pullTokens(image)
		if err != nil {
			return nil, fmt.Errorf("mint registry pull token: %w", err)
		}
		if ok {
			return &docker.RegistryAuth{Bearer: tok}, nil
		}
	}
	if c.registryCreds == nil {
		return nil, fmt.Errorf("service declares a registry credential but no registry credential store is configured")
	}
	cred, err := c.registryCreds.GetRegistryCredential(ctx, credentialID)
	if err != nil {
		return nil, fmt.Errorf("get registry credential %q: %w", credentialID, err)
	}

	if !docker.CredentialFitsImage(cred.RegistryHost, image) {
		// The login belongs to another registry: pull anonymously rather than send it there.
		return nil, nil
	}

	if c.secretResolver == nil {
		return nil, fmt.Errorf("service declares a registry credential but no secret resolver is configured")
	}
	password, err := c.secretResolver.Resolve(ctx, store.RegistryCredentialSecretsKey(credentialID), "password")
	if err != nil {
		return nil, fmt.Errorf("resolve registry credential password: %w", err)
	}
	return &docker.RegistryAuth{Username: cred.Username, Password: password}, nil
}

func (c *Controller) resolveStorageEnv(ctx context.Context, targetID string) (map[string]string, error) {
	if c.storageTargets == nil {
		return nil, fmt.Errorf("service declares a storage target but no storage target store is configured")
	}
	target, err := c.storageTargets.GetBackupTarget(ctx, targetID)
	if err != nil {
		return nil, fmt.Errorf("get backup target %q: %w", targetID, err)
	}
	// Checked before any secret is read: an account key must never reach a container as an S3 key.
	if kind := store.NonS3TargetKind(target.Endpoint); kind != "" {
		return nil, fmt.Errorf("storage target %q is %s, app storage needs an S3 compatible target", targetID, kind)
	}

	if c.secretResolver == nil {
		return nil, fmt.Errorf("service declares a storage target but no secret resolver is configured")
	}
	secretsKey := store.BackupTargetSecretsKey(targetID)
	accessKeyID, err := c.secretResolver.Resolve(ctx, secretsKey, "access_key_id")
	if err != nil {
		return nil, fmt.Errorf("resolve storage target access key: %w", err)
	}
	secretAccessKey, err := c.secretResolver.Resolve(ctx, secretsKey, "secret_access_key")
	if err != nil {
		return nil, fmt.Errorf("resolve storage target secret key: %w", err)
	}
	if accessKeyID == "" || secretAccessKey == "" {
		return nil, fmt.Errorf("storage target %q holds no key of its own", targetID)
	}

	env := map[string]string{
		envKeyS3Bucket:    target.Bucket,
		envKeyS3AccessKey: accessKeyID,
		envKeyS3SecretKey: secretAccessKey,
	}
	if target.Endpoint != "" {
		env[envKeyS3Endpoint] = target.Endpoint
	}
	if target.Region != "" {
		env[envKeyS3Region] = target.Region
	}
	return env, nil
}

// runPreDeployHook runs desired.Hooks.PreDeploy (if configured) inside
// containerID via runHook. See ensureReplicaRunning's own call site for
// the full timing contract; this method is only ever invoked there, for
// index 0 of a genuinely new container.
func (c *Controller) runPreDeployHook(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) error {
	if desired.Hooks == nil || desired.Hooks.PreDeploy == "" {
		return nil
	}
	command := desired.Hooks.PreDeploy
	ids := c.releaseIDs(ctx, state, desired)
	notice := ""
	if c.preDeployCheck != nil {
		n, skip, err := c.vetPreDeploy(ctx, ids, command)
		if err != nil {
			c.recordHookRun(ctx, store.HookTypePreDeploy, command, 0, n, err)
			return err
		}
		if skip {
			c.recordHookRun(ctx, store.HookTypePreDeploy, command, 0, n, errPreDeploySkipped)
			return c.savePreDeployRun(ctx, state, desired, store.PreDeploySkipped)
		}
		notice = n
	}
	if err := c.savePreDeployRun(ctx, state, desired, store.PreDeployStarted); err != nil {
		return err
	}
	runErr := c.runHook(ctx, state.ID, store.HookTypePreDeploy, command, notice)
	if err := c.finishPreDeployRun(ctx, state.ID, runErr); err != nil {
		// Unrecorded, so a later pass could not tell it finished: this container must not take over.
		return errors.Join(runErr, err)
	}
	if runErr != nil {
		return runErr
	}
	c.rememberPreDeploy(ctx, ids, command)
	return nil
}

// runPostDeployHookIfConfigured runs desired.Hooks.PostDeploy (if
// configured) inside targets[0], the primary replica, once per deploy,
// after every target is confirmed running and ready and every stale
// container has already been removed (finishReconcile's own call site):
// the full cutover this pass performs has already succeeded by the time
// this runs. A failure here is therefore never rolled back the way a
// pre-deploy hook failure is: the healthy, already-serving container(s)
// stay up, and the failure only ever downgrades the returned Reason
// (finishReconcile's own PostDeployHookFailed branch), not Status,
// matching this codebase's existing "the important fact, a healthy set
// is serving, is still true" tolerance (RunningStaleCleanupFailed/
// DeployedMetricRecordFailed above). In keeping with this project's bias
// toward surfacing a boring problem loudly rather than swallowing it,
// this failure still surfaces: the returned error propagates through
// reconcile.Engine's own logging, and the outcome is persisted via
// hookRuns for GET /api/v1/apps/{name}/hook-runs, it just never undoes a
// cutover that already succeeded.
func (c *Controller) runPostDeployHookIfConfigured(ctx context.Context, targets []string, desired *store.DesiredService) error {
	if desired.Hooks == nil || desired.Hooks.PostDeploy == "" || !c.replicaIndexes.holdsPrimary() {
		return nil
	}
	primary := targets[0]
	state, err := c.runtime.InspectByName(ctx, primary)
	if err != nil {
		return fmt.Errorf("inspect %q for post-deploy hook: %w", primary, err)
	}
	if state == nil || !state.Running {
		return fmt.Errorf("%q is not running, cannot run post-deploy hook", primary)
	}
	return c.runHook(ctx, state.ID, store.HookTypePostDeploy, desired.Hooks.PostDeploy, "")
}

// hookLimit is the live deploy.hook_timeout, falling back to the static default when unset.
func (c *Controller) hookLimit(ctx context.Context) time.Duration {
	if c.hookTimeoutSource != nil {
		if d := c.hookTimeoutSource(ctx); d > 0 {
			return d
		}
	}
	return c.hookTimeout
}

// runHook execs command inside containerID via a shell ("sh", "-c",
// command), so an app.yaml hook string can use ordinary shell syntax
// (&&, pipes, env expansion) the same way execRequest's own doc comment
// (internal/api/exec.go) documents that same "sh", "-c" escape hatch
// for, without every hook author needing to pre-split their command into
// argv themselves. Bounded by c.hookTimeout; output up to hookOutputCap
// plus (on a nonzero exit) stderr are persisted via hookRuns if
// configured, always best-effort: see recordHookRun's own doc comment
// for why a persistence failure never changes the outcome this method
// itself reports.
func (c *Controller) runHook(ctx context.Context, containerID, hookType, command, notice string) error {
	limit := c.hookLimit(ctx)
	defer ownTimeLimit(ctx, limit)()
	hookCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	rc, err := c.runtime.Exec(hookCtx, containerID, []string{"sh", "-c", command})
	if err != nil {
		c.recordHookRun(ctx, hookType, command, 0, "", err)
		if hookStartUnknown(hookCtx, err) {
			return fmt.Errorf("start hook: %w: %w", errHookUnfinished, err)
		}
		return fmt.Errorf("start hook: %w", err)
	}
	defer func() {
		_ = rc.Close()
	}()

	buf := &cappedBuffer{limit: hookOutputCap}
	_, readErr := io.Copy(buf, rc)

	var execErr *docker.ExecExitError
	switch {
	case readErr == nil:
		c.recordHookRun(ctx, hookType, command, 0, notice+buf.String(), nil)
		return nil
	case errors.As(readErr, &execErr):
		output := buf.String()
		if execErr.Stderr != "" {
			output += "\n" + execErr.Stderr
		}
		c.recordHookRun(ctx, hookType, command, execErr.ExitCode, notice+output, readErr)
		if hookType == store.HookTypePreDeploy && c.hookKilled(ctx, containerID, execErr.ExitCode) {
			return fmt.Errorf("exited %d: %s: %w", execErr.ExitCode, execErr.Stderr, errHookUnfinished)
		}
		return fmt.Errorf("exited %d: %s", execErr.ExitCode, execErr.Stderr)
	default:
		c.recordHookRun(ctx, hookType, command, 0, notice+buf.String(), readErr)
		return fmt.Errorf("read output: %w: %w", errHookUnfinished, readErr)
	}
}

// recordHookRun persists run's outcome via hookRuns, if configured.
// Best-effort: a persistence hiccup here must never change whether the
// hook itself is treated as having passed or failed, that outcome is
// already fixed by runHook's own return value by the time this is
// called, the same "one failure must not mask another, unrelated one"
// shape reconcileRolling's own per-step retirement failure (`_ =
// c.removeContainers(...)`) already tolerates in this file.
func (c *Controller) recordHookRun(ctx context.Context, hookType, command string, exitCode int, output string, hookErr error) {
	if c.hookRuns == nil {
		return
	}
	// A cut off run is the one whose output is needed most.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := c.hookRuns.UpsertHookRun(ctx, store.HookRun{
		ServiceName: c.serviceName,
		HookType:    hookType,
		Command:     command,
		ExitCode:    exitCode,
		Success:     hookErr == nil,
		Output:      output,
		RanAt:       time.Now(),
	}); err != nil {
		slog.Warn("reconcile: hook run evidence write failed, diagnostics are incomplete", slog.String("service", c.serviceName), slog.String("hook", hookType), slog.String("error", err.Error()))
	}
}

// cappedBuffer accumulates up to limit bytes and silently discards the
// rest while still reporting every Write as fully successful, the same
// contract internal/api/exec.go's own cappedWriter establishes for the
// identical "an unbounded buffer fed by a command this package doesn't
// control is not acceptable" reason; kept as this package's own
// unexported copy rather than an exported one there, since the two live
// in different packages with no shared internal one to hang a common
// helper off of.
type cappedBuffer struct {
	buf   []byte
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if remaining := b.limit - len(b.buf); remaining > 0 {
		if len(p) > remaining {
			b.buf = append(b.buf, p[:remaining]...)
		} else {
			b.buf = append(b.buf, p...)
		}
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	return string(b.buf)
}

// readinessCrashError is waitReady's signal that the container exited or
// was OOM-killed before its readiness probe ever succeeded, so the
// condition names the exit instead of a generic probe timeout.
type readinessCrashError struct {
	containerName string
	exit          docker.ExitState
	observedAt    time.Time
}

func newCrashError(name string, es docker.ExitState) *readinessCrashError {
	return &readinessCrashError{containerName: name, exit: es, observedAt: time.Now()}
}

func (e *readinessCrashError) verdict() deploysafety.ExitVerdict {
	return deploysafety.ClassifyExit(deploysafety.WorkloadService, deploysafety.ExitPhaseReadiness, exitObservation(e.exit, e.observedAt))
}

func (e *readinessCrashError) Error() string { return e.verdict().Message }

func exitObservation(es docker.ExitState, observedAt time.Time) deploysafety.ExitObservation {
	return deploysafety.ExitObservation{
		Running: es.Running, OOMKilled: es.OOMKilled, ExitCode: es.ExitCode,
		StartedAt: es.StartedAt, FinishedAt: es.FinishedAt, ObservedAt: observedAt,
	}
}

// maxCrashCheckInterval caps how long a container can be dead before
// waitReady notices, whatever the readiness probe's own interval is.
const maxCrashCheckInterval = time.Second

// effectiveReadyBudget returns desired's own per-service override
// (store.ServiceHealth.ReadyTimeout, app.yaml's health.readyTimeout)
// when set, falling back to c.readyBudget (WithReadyBudget's
// construction-time value, defaultReadyBudget if that option was never
// applied) otherwise. Read fresh from desired on every call, the same
// "no cached decision" shape Reconcile itself already has, so this stays
// level-triggered: a redeploy that changes readyTimeout takes effect on
// its own next wait, never a stale value from an earlier pass.
func (c *Controller) effectiveReadyBudget(desired *store.DesiredService) time.Duration {
	defaults := c.health()
	budget := defaults.ReadyBudget
	if desired.Health != nil && desired.Health.ReadyTimeout > 0 {
		budget = desired.Health.ReadyTimeout
	}
	// A startup probe standing in as the gate may take its whole failure budget to pass.
	if readinessProbeFor(desired) == nil {
		if sp := startupProbeFor(desired); sp != nil {
			budget = max(budget, startupWindow(*sp, defaults))
		}
	}
	return budget
}

// waitReady gates a freshly (re)started container on its readiness
// probe. A service with no readiness config, or an HTTP probe but no port
// (a worker with nothing listening), is ready the moment it's running.
func (c *Controller) waitReady(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) error {
	readiness := c.deployReadinessProbeFor(desired)
	c.noteImplicitReadiness(ctx, state.Name, desired, readiness)
	if readiness == nil {
		return c.watchStartup(ctx, state.Name, desired)
	}

	target, err := c.probeTarget(ctx, state, *readiness, desired.Port, desired.NodeID)
	if err != nil {
		// No published port here almost always means the container
		// already died (Docker clears bindings once it stops).
		if crash := c.exitedCrash(ctx, state.Name); crash != nil {
			return crash
		}
		return fmt.Errorf("readiness probe: %w", err)
	}

	probeCtx, cancel := context.WithTimeout(ctx, c.effectiveReadyBudget(desired))
	defer cancel()

	cfg := c.wakeProbeConfig(ctx, desired, readiness.ProbeConfig())

	readyErr := make(chan error, 1)
	go func() { readyErr <- c.deployProber(ctx, desired).WaitReady(probeCtx, target, cfg) }()

	// inspector is present only for a Runtime that can tell "still
	// starting" apart from "already exited/OOM-killed" (docker.Client
	// locally, the gRPC agent transport for a remote node; most test
	// fakes don't, and gracefully just don't get the fast-fail below).
	crashErr := make(chan error, 2)
	// An app with a health port may listen on it alone for a while, which is no mismatch.
	if desired.Port > 0 && !cfg.IsExec() && len(healthPorts(desired)) == 0 {
		go watchPortMismatch(probeCtx, c.runtime, state.ID, desired.Port, cfg.Interval, crashErr)
	}
	inspector, ok := c.runtime.(docker.ExitStateInspector)
	if ok {
		go watchForCrash(probeCtx, inspector, state.Name, cfg.Interval, crashErr)
	}

	err = c.awaitReady(ctx, desired, state.Name, readyErr, crashErr)
	return c.withPortHint(ctx, err, state, desired, cfg)
}

// withPortHint adds the probed port and the real listeners to a plain
// readiness timeout. Crashes, superseded waits and confirmed mismatches
// already carry their own cause.
func (c *Controller) withPortHint(ctx context.Context, err error, state *docker.ContainerState, desired *store.DesiredService, cfg probe.Config) error {
	var crash *readinessCrashError
	var mismatch *portMismatchError
	if err == nil || desired.Port <= 0 || cfg.IsExec() || len(healthPorts(desired)) > 0 || errors.Is(err, errSuperseded) || errors.As(err, &crash) || errors.As(err, &mismatch) {
		return err
	}
	// The hint execs into the container after the budget ran out, so it gets the
	// app's own per-check timeout: a frozen container must not stall the pass.
	limit := cfg.Timeout
	if limit <= 0 {
		limit = probe.LimitsFromEnv(os.LookupEnv).DefaultTimeout
	}
	hctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if hint := portFailureHint(hctx, c.runtime, state.ID, desired.Port); hint != "" {
		return fmt.Errorf("%w: %s", err, hint)
	}
	return err
}

// awaitReady waits for the readiness or crash verdict. On an unpinned port it
// also revives the last ready release if it dies meanwhile, so the wait of a
// failing deploy does not extend an outage. crashErr may be nil.
func (c *Controller) awaitReady(ctx context.Context, desired *store.DesiredService, candidate string, readyErr, crashErr <-chan error) error {
	// The ticker also re-reads desired state, so a rollback or new deploy
	// ends the wait instead of waiting out the full readiness budget.
	t := time.NewTicker(c.effectiveReviveWatch())
	defer t.Stop()
	// A takeover stopped the old release on purpose: reviving it would
	// put two writers or two binders next to the candidate.
	takeover := c.planHandoff(ctx, desired).stopFirst()
	for {
		select {
		case err := <-readyErr:
			if err != nil {
				return fmt.Errorf("readiness probe: %w", err)
			}
			return nil
		case err := <-crashErr:
			return err
		case <-t.C:
			if c.desiredSuperseded(ctx, desired) {
				return errSuperseded
			}
			if !takeover && desired.HostPort == nil && len(desired.PublishedPorts) == 0 {
				c.reviveIfDead(ctx, []string{candidate}, desired, false)
			}
		}
	}
}

// errSuperseded ends a create or a readiness wait whose desired state changed under it.
// It is not a failure of the old release: nothing is recorded against it.
var errSuperseded = errors.New("desired state changed during this pass")

// desiredSuperseded reports whether the stored desired state now differs from
// what this pass began with in a way that makes the pass's work moot. A store
// error keeps waiting: the next tick or the pass end decides.
func (c *Controller) desiredSuperseded(ctx context.Context, began *store.DesiredService) bool {
	now, err := c.store.GetDesiredService(ctx, c.serviceName)
	if err != nil || now == nil {
		return false
	}
	return desiredChanged(began, now)
}

func desiredChanged(a, b *store.DesiredService) bool {
	return a.Image != b.Image || a.RestartNonce != b.RestartNonce || a.Replicas != b.Replicas || a.Suspended != b.Suspended || a.MaintenanceHold != b.MaintenanceHold || a.NodeID != b.NodeID
}

// abortSuperseded stops the candidate without recording a failure or arming
// the handoff retry delay, and puts back any release freed for it. The normal
// stale logic removes the stopped container on the next pass.
func (c *Controller) abortSuperseded(ctx context.Context, target string, released []docker.ContainerState) error {
	if state, err := c.runtime.InspectByName(ctx, target); err == nil && state != nil && state.Running {
		_ = c.stopContainer(ctx, state.ID)
	}
	if len(released) > 0 {
		if err := c.gaveWay(ctx, target); err != nil {
			return fmt.Errorf("%w (%w)", errSuperseded, err)
		}
		if err := c.restoreReleased(ctx, released); err != nil {
			return fmt.Errorf("%w (and the previous release could not be restored: %w)", errSuperseded, err)
		}
	}
	return errSuperseded
}

// verifyRunningReady re-checks the readiness of a replica Docker already
// reports as Running, the level-triggered counterpart to waitReady's
// once-per-(re)start wait.
//
// Single attempt, not waitReady's full readyBudget wait: the reconcile
// loop is the retry loop, and controllers run sequentially, so budgeting
// a minute here for one unready replica would stall every other
// service's reconcile behind it.
func (c *Controller) verifyRunningReady(ctx context.Context, state *docker.ContainerState, desired *store.DesiredService) error {
	readiness := readinessProbeFor(desired)
	if readiness == nil {
		// The container list can lag an exit a live inspect already sees.
		if crash := c.exitedCrash(ctx, state.Name); crash != nil {
			return crash
		}
		return nil
	}

	target, err := c.probeTarget(ctx, state, *readiness, desired.Port, desired.NodeID)
	if err != nil {
		// Not evaluated, not failed: an unreachable node must never flip a
		// serving app unhealthy.
		if c.probeUnreachableLogged.CompareAndSwap(false, true) {
			slog.Warn("reconcile: readiness recheck skipped, probe target unreachable", slog.String("service", c.serviceName), slog.String("error", err.Error()))
		}
		return nil
	}
	c.probeUnreachableLogged.Store(false)

	probeErr := c.prober().Check(ctx, target, readiness.ProbeConfig())
	if probeErr == nil {
		return nil
	}
	if crash := c.exitedCrash(ctx, state.Name); crash != nil {
		return crash
	}
	return fmt.Errorf("readiness recheck for %q: %w", state.Name, probeErr)
}

// exitedCrash reports why name stopped running, or nil when it is still
// running or the runtime can't tell (docker.ExitStateInspector is
// optional). ContainerState.Running comes from Docker's container list,
// which can still show a container that a real inspect already knows has
// exited or been OOM-killed: that gap is exactly what makes an unready
// replica look healthy.
func (c *Controller) exitedCrash(ctx context.Context, name string) *readinessCrashError {
	inspector, ok := c.runtime.(docker.ExitStateInspector)
	if !ok {
		return nil
	}
	state, err := inspector.InspectExitState(ctx, name)
	if err != nil || state == nil || (state.Running && !state.Restarting) {
		return nil
	}
	exit := *state
	exit.Running = false
	return newCrashError(name, exit)
}

// crashWatchLogAfter is how many consecutive inspect errors the crash watcher tolerates before logging.
const crashWatchLogAfter = 5

// watchForCrash polls name's live exit state on interval (defaulted per
// maxCrashCheckInterval) until ctx is done or the container has
// stopped running, in which case it sends a *readinessCrashError
// describing why and returns. out is buffered by 1, so this goroutine
// never blocks or leaks if waitReady's own select already returned via
// the readiness probe branch first.
func watchForCrash(ctx context.Context, inspector docker.ExitStateInspector, name string, interval time.Duration, out chan<- error) {
	// Inspect is cheap; a 30s probe interval must not mean a 30s blind spot.
	if interval <= 0 || interval > maxCrashCheckInterval {
		interval = maxCrashCheckInterval
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	inspectFails := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			state, err := inspector.InspectExitState(ctx, name)
			if err != nil {
				inspectFails++
				if inspectFails == crashWatchLogAfter {
					slog.Warn("reconcile: crash watcher cannot inspect container", slog.String("container", name), slog.Int("consecutive_errors", inspectFails), slog.String("error", err.Error()))
				}
				continue
			}
			inspectFails = 0
			if state == nil || state.Running {
				continue
			}
			out <- newCrashError(name, *state)
			return
		}
	}
}

// removeStale finds every container for this service other than keep
// and stops and removes each. Level-triggered by construction: it
// re-derives "what's stale" from Docker's current state every call,
// never from a remembered list of past container names.
// removeStale finds every container for this service other than one of
// keep and stops and removes each. Level-triggered by construction: it
// re-derives "what's stale" from Docker's current state every call,
// never from a remembered list of past container names. keep is
// typically the full current replica target set (reconcileBlueGreen);
// an empty keep (reconcileRecreate's own use of the lower-level
// staleContainers+removeContainers pair below) is a valid way to find
// literally everything for this service.
func (c *Controller) removeStale(ctx context.Context, keep []string) error {
	stale, err := c.staleContainers(ctx, keep)
	if err != nil {
		return err
	}
	return c.removeContainers(ctx, stale)
}

// staleContainers lists every container for this service other than one
// of keep, applying the same ownsContainer boundary check removeStale
// itself relied on before this was split out: ListByPrefix is a bare
// string-prefix match, not a service boundary (internal/spec's
// service-name validation permits hyphens freely, so a service named
// "web" also prefix-matches containers belonging to a differently-named
// service like "web-worker"), so only a container whose name is exactly
// one of this service's own replicaContainerName shapes is ever
// considered, regardless of whether it's in keep. ownsInstance below
// applies a second, independent boundary check on top: a name match
// alone doesn't rule out another control-plane instance sharing this
// same Docker daemon happening to run a service with the identical name
// and image hash (see internal/spec.InstanceLabelKey's own doc comment).
func (c *Controller) staleContainers(ctx context.Context, keep []string) ([]docker.ContainerState, error) {
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		return nil, fmt.Errorf("list containers for %s: %w", c.serviceName, err)
	}
	return c.filterStale(all, keep), nil
}

// filterStale is staleContainers' pure filtering half.
func (c *Controller) filterStale(all []docker.ContainerState, keep []string) []docker.ContainerState {
	keepSet := make(map[string]bool, len(keep))
	for _, name := range keep {
		keepSet[name] = true
	}

	var stale []docker.ContainerState
	for _, cs := range all {
		if keepSet[cs.Name] || c.keptByIndex(cs.Name) || !ownsContainer(c.serviceName, cs.Name) || !c.ownsInstance(cs) {
			continue
		}
		stale = append(stale, cs)
	}
	return stale
}

// keptByIndex reports whether name is a replica a spread still owes its old node until the commit,
// whichever release produced it.
func (c *Controller) keptByIndex(name string) bool {
	if len(c.keptIdx) == 0 || !ownsContainer(c.serviceName, name) {
		return false
	}
	idx := 0
	if i := strings.LastIndex(name, "-r"); i > len(c.serviceName) {
		if n, err := strconv.Atoi(name[i+2:]); err == nil {
			idx = n
		}
	}
	return slices.Contains(c.keptIdx, idx)
}

// ownsInstance reports whether cs was created by this same control-plane
// instance, and so is safe for this Controller's own cleanup to remove.
func (c *Controller) ownsInstance(cs docker.ContainerState) bool {
	if c.instanceID == "" {
		return true
	}
	id, labeled := cs.Labels[appspec.InstanceLabelKey]
	return !labeled || id == c.instanceID
}

// mergeLabel returns a copy of labels with key=value added, leaving the
// caller's own map untouched. Used to stamp internal/spec.InstanceLabelKey
// onto a container spec without createAndStart mutating desired.Labels,
// which store.DesiredService owns.
// incarnationBackfiller is implemented by the real store; fakes without it keep legacy rows legacy.
type incarnationBackfiller interface {
	EnsureServiceIncarnation(ctx context.Context, name string) (string, error)
}

const reasonIncarnationMismatch = "IncarnationMismatch"

// withIncarnation fills a legacy row's missing id on the first pass, on a copy so the store's value is never mutated.
func (c *Controller) withIncarnation(ctx context.Context, desired *store.DesiredService) *store.DesiredService {
	if desired.Incarnation != "" {
		return desired
	}
	b, ok := c.store.(incarnationBackfiller)
	if !ok {
		return desired
	}
	id, err := b.EnsureServiceIncarnation(ctx, desired.Name)
	if err != nil || id == "" {
		return desired
	}
	cp := *desired
	cp.Incarnation = id
	return &cp
}

// incarnationMismatch is true only for a container labeled with another life's id; an unlabeled one is a legacy container and is kept.
func incarnationMismatch(state *docker.ContainerState, desired *store.DesiredService) bool {
	if state == nil || desired.Incarnation == "" {
		return false
	}
	got, labeled := state.Labels[appspec.IncarnationLabelKey]
	return labeled && got != desired.Incarnation
}

func mergeLabel(labels map[string]string, key, value string) map[string]string {
	out := make(map[string]string, len(labels)+1)
	for k, v := range labels {
		out[k] = v
	}
	out[key] = value
	return out
}

// removeContainers stops and removes every container in cs, continuing
// past an individual failure rather than aborting the batch, and
// returning the first error encountered (if any) once every container
// has been attempted: one stuck container must not block cleanup of the
// rest, the same "one broken resource must not block others" principle
// this codebase's own dynamicSource doc comment already applies to a
// reconcile pass across services.
func (c *Controller) removeContainers(ctx context.Context, cs []docker.ContainerState) error {
	var firstErr error
	for _, container := range cs {
		c.thawForStop(ctx, container)
		if err := c.stopContainer(ctx, container.ID); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("stop stale container %s: %w", container.Name, err)
		}
		if err := c.removeContainer(ctx, container.ID); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("remove stale container %s: %w", container.Name, err)
		}
		if err := c.removeSidecarsOf(ctx, container.Name); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// PrimaryAddr picks the address a readiness probe should hit: the sole
// port binding a service with exactly one declared port produces.
// Exported so internal/api's health-discovery endpoint (apps_health_discover.go)
// can resolve the same address without reimplementing this lookup.
func PrimaryAddr(state *docker.ContainerState, port int) (string, error) {
	p, ok := docker.PrimaryPort(state.Ports, port)
	if !ok {
		return "", fmt.Errorf("container %s has no published tcp port to probe", state.Name)
	}
	return "127.0.0.1:" + strconv.Itoa(p.HostPort), nil
}

// hashLen is the number of hex characters ContainerName keeps from the
// image's hash. Shared with ownsContainer so the two stay in lockstep:
// the length that identifies "this is one of my containers" has to
// exactly match the length ContainerName actually produces.
const hashLen = 8

// ContainerName derives a stable, unique-per-image name so the
// level-triggered check "does the right container exist" needs no
// memory beyond what Docker itself can answer. Two deploys of the same.
func ContainerName(serviceName, image, restartNonce string) string {
	key := image
	if restartNonce != "" {
		key = image + "\x00" + restartNonce
	}
	sum := sha256.Sum256([]byte(key))
	return serviceName + "-" + hex.EncodeToString(sum[:])[:hashLen]
}

// replicaContainerName is ContainerName generalized to replica index.
// index 0 returns exactly what ContainerName returns, byte for byte: a
// single-replica service (every service before this field existed, and
// every service that never sets replicas going forward) must get the
// identical name it always has, both so an upgrade never orphans an
// already-running container under a new name it doesn't recognize, and
// so internal/reconcile/ingress's own call to the exported ContainerName
// (its own doc comment: "derive the exact same name to find a service's
// currently active container") keeps finding the right one without that
// package needing to know replicas exist at all. Replica index N>0 gets
// an additional "-rN" suffix; ownsContainer below recognizes both forms.
func replicaContainerName(serviceName, image, restartNonce string, index int) string {
	base := ContainerName(serviceName, image, restartNonce)
	if index == 0 {
		return base
	}
	return base + "-r" + strconv.Itoa(index)
}

// ownsContainer reports whether name is one this service's
// replicaContainerName could have produced for some image and replica
// index: serviceName + "-" + an hashLen-character hex image hash,
// optionally followed by "-rN" for replica index N>0. A plain prefix
// match isn't enough: service names may contain hyphens (internal/spec's
// nameLike permits them), so a service named "web" string-prefix-matches
// containers belonging to an entirely different, differently-owned
// service like "web-worker". Without this exact check, stale-container
// cleanup would treat another service's live container as one of "web"'s
// own stale leftovers and remove it.
func ownsContainer(serviceName, name string) bool {
	suffix, ok := strings.CutPrefix(name, serviceName+"-")
	if !ok || len(suffix) < hashLen {
		return false
	}
	hash, rest := suffix[:hashLen], suffix[hashLen:]
	for _, r := range hash {
		if !isHexDigit(r) {
			return false
		}
	}
	if rest == "" {
		return true // replica 0: no "-rN" suffix at all
	}
	replicaIndex, ok := strings.CutPrefix(rest, "-r")
	if !ok || replicaIndex == "" {
		return false
	}
	for _, r := range replicaIndex {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isHexDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')
}

// defaultNetworkPrefix is used when WithNetworkPrefix is never called,
// or called with "": a fixed, brand-independent fallback, the same
// reasoning internal/spec.ReservedLabelPrefix's own doc comment gives
// for not deriving a validation/naming boundary from brand.ShortName
// (runtime-configurable, so a value that can change between deploys
// must never be the only thing standing between "reachable by its old
// name" and "reachable by its new one").
const defaultNetworkPrefix = "platform"

// NetworkName derives the per-app Docker network name every service
// belonging to appID shares: "<prefix>-app-<appID>". Exported so
// NetworkCleanupController (network_cleanup.go) can derive the exact
// same name a running app's containers are actually attached to,
// without reimplementing this naming rule a second time and risking the
// two drifting apart, the same reasoning ContainerName's own doc
// comment already gives for internal/reconcile/ingress's identical
// reuse of that function.
func NetworkName(prefix, appID string) string {
	if prefix == "" {
		prefix = defaultNetworkPrefix
	}
	return prefix + appNetworkInfix + appID
}

// serviceAlias picks the name a sibling service on desired's per-app
// network can reach it by. Every App this codebase produces (the
// migrations/0039_apps.sql backfill, and internal/api's own
// ensureAppLinked) has App.ID == App.Name, so stripping desired.AppID
// (not a separately looked-up App.Name) as a "<appID>-" prefix off
// desired.Name is exactly stage 2's "appName-serviceKey" naming
// convention (apps_group.go's own doc comment) without this controller
// needing an AppLister dependency just to resolve one name. A service
// whose name doesn't carry that prefix, the common single-service case
// where the service's own name already equals its app's name (e.g.
// AppID "web", Name "web"), falls back to its own full name, still a
// plausible, stable name a sibling could use to reach it.
func serviceAlias(desired *store.DesiredService) string {
	if alias, ok := strings.CutPrefix(desired.Name, desired.AppID+"-"); ok && alias != "" {
		return alias
	}
	return desired.Name
}

func toContainerSpec(name string, desired *store.DesiredService) (docker.ContainerSpec, error) {
	spec := docker.ContainerSpec{
		Name:      name,
		Image:     desired.Image,
		Env:       desired.Env,
		Labels:    desired.Labels,
		ForcePull: desired.PullPolicy == store.PullPolicyAlways,
	}
	if len(desired.Command) > 0 {
		spec.Command = desired.Command
	}
	if len(desired.Entrypoint) > 0 {
		spec.Entrypoint = desired.Entrypoint
	}
	spec.User, spec.WorkingDir = desired.User, desired.WorkingDir
	if err := desired.Runtime.Validate(); err != nil {
		return spec, fmt.Errorf("stored runtime options no longer pass validation, edit them in the app spec: %w", err)
	}
	applyRuntimeOptions(&spec, desired.Runtime)
	// The hardening profile drops ALL and adds this record back, so only approved grants reach the container.
	spec.CapAdd = plainCaps(desired.GrantedCaps)
	if extra := desired.Runtime.NormalizedCapAdd(); len(extra) > 0 {
		spec.CapAdd = append(spec.CapAdd, extra...)
	}
	if desired.Port != 0 {
		// BindAddress (migrations/0103_service_bind_address.sql): which
		// interface Port (and HostPort, if pinned) binds to. Every
		// published port defaulted to 0.0.0.0 unconditionally before this
		// field existed, a real security gap; store.SaveDesiredService
		// already resolves BindAddress to a concrete value on every save,
		// so a Resolve error here would mean stored state got corrupted
		// some other way.
		hostIP, err := bindaddr.Resolve(desired.BindAddress)
		if err != nil {
			return docker.ContainerSpec{}, fmt.Errorf("bind address: %w", err)
		}
		binding := docker.PortBinding{ContainerPort: desired.Port, HostIP: hostIP}
		if desired.HostPort != nil {
			binding.HostPort = *desired.HostPort
		}
		spec.Ports = []docker.PortBinding{binding}
	}
	if len(desired.PublishedPorts) > 0 {
		// A port without its own bind follows the routed port's, so it is private unless the service is public.
		for _, p := range desired.PublishedPorts {
			hostIP, err := bindaddr.Resolve(p.EffectiveBind(desired.BindAddress))
			if err != nil {
				return docker.ContainerSpec{}, fmt.Errorf("bind address of published port %s: %w", p, err)
			}
			spec.Ports = append(spec.Ports, docker.PortBinding{ContainerPort: p.ContainerPort, HostPort: p.HostPort, HostIP: hostIP, Protocol: p.EffectiveProtocol()})
		}
	}
	// After the main port, which applyMeshBind expects first.
	spec.Ports = append(spec.Ports, healthPortBindings(desired)...)
	if desired.Resources != nil {
		spec.Resources = &docker.Resources{
			MemoryBytes:     desired.Resources.MemoryBytes,
			NanoCPUs:        desired.Resources.NanoCPUs,
			SwapMemoryBytes: desired.Resources.SwapMemoryBytes,
			CPUSetCPUs:      desired.Resources.CPUSetCPUs,
			IOReadBps:       desired.Resources.IOReadBps,
			IOWriteBps:      desired.Resources.IOWriteBps,
			NetMbit:         desired.Resources.NetMbit,
		}
		if g := desired.Resources.GPU; g != nil {
			spec.GPU = &docker.GPURequest{Count: g.Count, DeviceIDs: g.DeviceIDs}
		}
	}
	spec.ShmSizeBytes, spec.Labels = shmSpec(desired, spec.Labels)
	spec.Labels = readOnlyRootfsSpec(desired, spec.Labels)
	spec.Labels = runtimeOptionsSpec(desired, spec.Labels)
	for _, v := range desired.Volumes {
		spec.Volumes = append(spec.Volumes, docker.VolumeMount{Name: v.Name, ContainerPath: v.ContainerPath, ReadOnly: v.ReadOnly})
	}
	for _, m := range desired.BindMounts {
		spec.BindMounts = append(spec.BindMounts, docker.BindMount{HostPath: m.HostPath, ContainerPath: m.ContainerPath, ReadOnly: m.ReadOnly})
	}
	return spec, nil
}

func ready(reason string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: reason,
	}}}
}

// readyWithDetail is ready plus err's text as the condition Message:
// still serving, but with something an operator should see.
func readyWithDetail(reason string, err error) reconcile.Result {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: reason, Message: msg,
	}}}
}

func notReady(reason string, err error) reconcile.Result {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: reason, Message: msg,
	}}}
}

func unknownResult(reason string) reconcile.Result {
	return reconcile.Result{Conditions: []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionUnknown, Reason: reason,
	}}}
}
