// Package api implements the HTTP API the web frontend
// (1.10) and, later, the MCP layer both build on. Scope
// for this pass: GET /api/v1/brand, apps
// CRUD, deploy trigger and deploy history, single-admin-user session
// auth. No teams, no RBAC: explicitly out of scope until Phase 4.
//
// Routing uses the standard library's Go 1.22+ pattern-based
// http.ServeMux ("GET /api/v1/apps/{name}") rather than a router
// framework like Chi, per the project's rule against pulling in a heavy
// framework; the one thing a framework would earn its weight on here is
// auth middleware, and requireAuth below is a plain
// http.HandlerFunc-wrapping closure that stdlib's mux composes with
// directly, so there is no ergonomics gap stdlib doesn't already close.
//
// "App" here is layered directly on store.DesiredService
// (internal/store/service.go), the closest existing resource, rather
// than a new, speculative domain type. That surfaces real gaps instead
// of papering over them with a fuller model this package doesn't
// actually need to build yet:
//
//   - No replicas or strategy fields on an app: internal/spec's app.yaml
//     Service has them, store.DesiredService doesn't yet, so this API
//     can't expose what the store can't hold. Adding them is a
//     store-schema and deploy-pipeline change, not something this
//     package should invent on its own. Domains closed once that column
//     was added: appResource now carries Domains too.
//   - Deploy trigger (deploys.go) only updates desired_services.image; it
//     doesn't build anything. internal/build and
//     internal/deploy already exist and do that, but they're owned by a
//     different concurrent session as this package was written, so this
//     endpoint takes an already-built image tag as input, the same
//     mechanism used for rollback, run forward instead
//     of backward. POST /api/v1/apps/{name}/builds (builds.go,
//     handleTriggerBuild) closes this gap: it invokes the same
//     internal/deploy.Pipeline the git webhook receiver uses, given a git
//     source (repo_url/ref) in the request body, since no app has a
//     stored git/build config anywhere in this codebase yet (see
//     specServiceFromDesired's own doc comment for what that means for
//     fidelity versus the original app.yaml).
//   - Deploy history (deploys.go) returns the latest reconcile condition
//     per (controller, condition type) pair, which is genuinely all
//     internal/store.UpsertConditions persists today, not a row-per-
//     deploy-attempt log. A real deploy history table is a store-schema
//     addition this package deliberately didn't invent speculatively.
//
// cmd/levelrail/main.go's reconcile engine closed the gap noted above in
// an earlier draft of this comment: it now derives a dynamic controller
// set from the store every pass (reconcile.Engine.Source), so a deploy
// triggered through this API does reconcile on the next pass.
//
// Secrets: PUT /api/v1/apps/{name}/secrets/{key} sets a
// value, encrypted at rest via internal/secrets.Manager. Deliberately
// set-only, no GET: this package never decrypts a value for a response
// body, only internal/reconcile/application does, immediately before
// container creation. Available only when the control plane was started
// with a master key (WithSecretSetter); without one, the route returns
// 501.
//
// Auth foundation ("Dashboard & auth"): POST
// /api/v1/auth/register is the interactive first-run counterpart to
// BootstrapAdmin's env-var path, gated on "no admin row exists yet" at
// both the route and the mutation layer. Session auth stays exactly what
// this package was scoped as (single admin user, no teams, no RBAC); API
// tokens (POST/GET /api/v1/auth/tokens, DELETE .../{id}) are a separate,
// additive credential type for non-interactive callers (a future CLI,
// an MCP server), scoped to abilities (abilities.go:
// read, read:sensitive, write, deploy, root) checked fresh on every
// call by requireAbility, never a cached decision. Token management
// itself is session-only via requireAuth: a token can never mint or
// revoke another token on its own behalf. This shape (not theauth-go,
// not an all-or-nothing key) was a deliberate choice.
package api

import (
	"context"
	"crypto/ecdsa"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/appkeys"
	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/archive"
	"github.com/glincker/levelrail/internal/bucketwebhook"
	"github.com/glincker/levelrail/internal/certflow"
	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/compliance"
	"github.com/glincker/levelrail/internal/dbaudit"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/deviceconfig"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/hostactions"
	"github.com/glincker/levelrail/internal/hostconfig"
	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/hostpressure"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/nas/synology"
	"github.com/glincker/levelrail/internal/nodefailure"
	"github.com/glincker/levelrail/internal/nodeinsight"
	"github.com/glincker/levelrail/internal/nodemaint"
	"github.com/glincker/levelrail/internal/nodescale"
	"github.com/glincker/levelrail/internal/reconcile/cloudflaretunnel"
	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/repolist"
	"github.com/glincker/levelrail/internal/rollbackref"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sandbox"
	"github.com/glincker/levelrail/internal/schedulescan"
	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/termrec"
	"github.com/glincker/levelrail/internal/wakeonlan"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/cleanup"
	"github.com/glincker/levelrail/internal/deployreceipt"
	"github.com/glincker/levelrail/internal/dnsinspect"
	"github.com/glincker/levelrail/internal/dnsstatus"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/link"
	"github.com/glincker/levelrail/internal/meshpath"
	meshnet "github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/standalone"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/statuswebhook"

	"github.com/glincker/levelrail/internal/azuredevops"
	"github.com/glincker/levelrail/internal/bitbucketapp"
	"github.com/glincker/levelrail/internal/bitbucketserver"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/changelog"
	"github.com/glincker/levelrail/internal/datamigrate"
	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/dbrotate"
	"github.com/glincker/levelrail/internal/dbupgrade"
	"github.com/glincker/levelrail/internal/ddns"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploylog"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/edgefw"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/email/maildns"
	"github.com/glincker/levelrail/internal/exposure"
	"github.com/glincker/levelrail/internal/ghrunner"
	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitlabapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/heartbeat"
	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/importplan"
	"github.com/glincker/levelrail/internal/outage"
	"github.com/glincker/levelrail/internal/peerbackup"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/registrycatalog"
	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/syslogin"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/threat"
	"github.com/glincker/levelrail/internal/transfer"
	"github.com/glincker/levelrail/internal/upgradesched"
	"github.com/glincker/levelrail/kit/dockerhub"
	"github.com/glincker/levelrail/kit/firewall"
	"github.com/glincker/levelrail/kit/upgrade"
	"golang.org/x/sync/singleflight"
)

// Router wires every internal/api handler onto one http.Handler.
type Router struct {

	// databaseBackups holds the names with a manual database backup in flight.
	databaseBackups sync.Map

	// schemaReads holds the databases whose schema is being read, so the background pass and a refresh never overlap.
	schemaReads sync.Map

	// queueReads holds one *queueCache per database, so many viewers cost one read.
	queueReads sync.Map

	// queueSeries caps how many queues of one database are recorded per day.
	queueSeries queueSeriesCap

	// folderDownloads counts the volume folder downloads running now.
	folderDownloads atomic.Int64
	// deployChecks limits the deploy checks that run at once, by hand or by the sampler.
	deployChecks deployCheckGate

	// hubScope keeps one router's Cloudflare read cache entries apart from another's in the shared layer.
	hubScopeOnce sync.Once
	hubScope     string

	containerUploads containerUploadGate
	addressChecks    appAddressChecks
	composeUploads   containerUploadGate // folder deploys being received, built or applied
	recreates        sync.Map            // app name to recreateMark, the last redeploy that recreated it
	sshGuard         sshGuardState

	doctorEdge *DoctorIngressEdge // set via SetDoctorIngressEdge
	// nil is valid: the resilience check reports the route snapshot as off.
	ingressResilience *IngressResilience

	dash        *dashboardCache // never nil after NewRouter; WithDashboardCache sets the ttl
	dashPrewarm bool
	siteDiag    siteDiagnosisCache

	statusBuckets statusBucketCache
	summaries     fleetSummaryCache
	imageArchs    imageArchCache

	logger                 *slog.Logger
	brand                  *brand.Brand
	changelogEntries       []changelog.Entry // nil is valid: GET /api/v1/changelog answers an empty list, see WithChangelog
	apps                   AppStore
	appGroups              AppGroupLister
	appCompose             AppComposeStore
	customTemplates        CustomTemplateStore
	templateCompat         TemplateCompatStore
	templateSources        TemplateSourceStore
	deploys                DeployStore
	databases              DatabaseStore
	auth                   AuthStore
	tokens                 TokenStore
	stackDrift             stackDriftToken
	iacDrift               stackDriftToken
	timeMachine            timeMachineState
	nodes                  NodeStore
	doctorLookupHost       func(ctx context.Context, host string) ([]string, error) // nil uses the system resolver
	agentCAFingerprint     string                                                   // empty: join tokens are returned without a CA pin
	nodeCerts              nodeCertConfig
	rolloutHalt            nodeinsight.RolloutHalt     // staged agent update halt, see waveWait
	agentVersions          nodeinsight.VersionTracker  // rollback target per node, see handleNodeAgentUpdate
	packageRegistries      PackageRegistryStore        // always set, private package registry rows and registry credential usage
	nodeProviderConns      NodeProviderConnectionStore // always set, connection metadata for node providers
	nodeProvisions         NodeProvisionStore          // always set, same "core Store interface" shape as cloudflareDNS above
	nodeProviderSecrets    NodeProviderSecrets         // nil is valid: POST /api/v1/node-providers and every node-providers/{provider}/... route return 501, same shape as cloudflareDNSSecrets above
	readinessSummary       readinessSummaryCache       // last account readiness counts per provider, in memory only
	nodeProviderCatalog    *providerCatalogCache       // always set (NewRouter constructs one unconditionally); purely in-memory, brief cache, see its own doc comment
	providerCaps           providerCapCache            // zero value usable; in-memory permission probe cache and learned write results
	oracleTestBase         string                      // plain HTTP fake endpoint for tests, empty in production
	hostingerTestBase      string                      // plain HTTP fake endpoint for tests, empty in production
	nodeProvisionerFactory NodeProvisionerFactory      // nil uses defaultNodeProvisionerFactory, overridable in this package's own tests
	sshProvisions          SSHNodeProvisionStore       // always set, same "core Store interface" shape as nodeProvisions above
	sshProvisioner         SSHProvisioner              // nil uses sshprovision.New(), overridable in this package's own tests
	templateConfigOnce     sync.Once                   // templateRequiresConfig is built on first catalog read, not at boot
	templateRequiresConfig map[string]bool
	projects               ProjectStore
	organizations          OrganizationStore
	environments           EnvironmentStore
	envProtect             envProtection
	egressDenials          EgressDenialReader
	plugins                *plugin.Manager     // plugin runtime, nil until SetPluginManager, see plugins.go
	cloudPlugins           cloudPluginHost     // overrides plugins for provider lookups in tests
	pluginFetch            plugin.FetchFunc    // nil uses plugin.Fetch, overridable in tests
	marketplace            *plugin.Marketplace // signed plugin index and one-click install, see plugins_marketplace.go
	cliConsole             *cliConsoleState    // web CLI console limits and config, see cli_console.go
	mobile                 *mobileState        // phone pairing rate limits, see mobile.go
	cliPair                *cliPairState       // CLI pairing rate limits, see cli_pairing.go
	peerPair               *apiRateLimiter     // peer backup pairing redeems per IP, see peer_backup.go
	// peerUploads shares per peer quota use between uploads; peerHTTP overrides the pairing client in tests.
	peerUploads          *peerbackup.Tracker
	peerHTTP             func() (*http.Client, error)
	appBrokers           AppBrokerStore                      // nil is valid: broker routes return 501
	secrets              SecretSetter                        // nil is valid: a control plane with no master key configured serves everything except secret-setting
	compliance           *compliance.Service                 // nil until SetCompliance: compliance routes answer 501
	rotation             atomic.Pointer[secretRotationState] // nil until SetSecretRotation: rotation policy endpoints answer 501
	secretLeakChecker    atomic.Pointer[SecretLeakChecker]   // nil until SetSecretLeakChecker: a finding cannot be closed as resolved
	composeSecrets       ComposeSecretStore                  // nil is valid: a compose file needing a generated secret fails loudly instead, see handleDeployCompose
	crashBreaker         atomic.Pointer[CrashBreaker]
	restartCounter       atomic.Pointer[RestartCounter]
	telemetry            TelemetryQuerier // nil is valid: metrics/logs query routes return 501, same shape as secrets above
	traces               TraceStore       // nil is valid: trace routes answer 501
	logPipelines         LogPipelineStore // nil is valid: log pipeline routes answer 501
	logBudgets           LogBudgetStore   // nil is valid: log budget routes answer 501
	logUsageCache        logUsageCache
	telemetryStorage     telemetryStorageState // nil store: telemetry storage routes answer 501
	traceKeys            traceKeyCache
	errTrack             errorTrackingState
	access               AccessSource // nil is valid: the access route answers 501
	fnInputs             functionInputs
	requestSummaryWindow time.Duration // 0 keeps defaultRequestSummaryWindow
	// requestLogThresholds are requestLoggingMiddleware's Warn/Error
	// duration bands (request_logging.go). Zero fields mean "use the
	// matching default", set via WithRequestLogThresholds;
	// cmd/levelrail/main.go resolves APP_SLOW_REQUEST_THRESHOLD/
	// APP_CRITICAL_REQUEST_THRESHOLD and calls it unconditionally, the
	// same "this package never reads the environment directly"
	// convention WithSessionTTL's own doc comment establishes.
	requestLogThresholds    requestLogThresholds
	loadShed                loadShedder
	slowRequests            slowRequestRing       // latest requests over the slow threshold, shown on the health page
	presence                *telemetry.Presence   // nil is valid: touches are no-ops
	logDrainHealth          logDrainHealthReader  // nil is valid: drain reads carry no delivery state
	alertRules              AlertRules            // nil is valid: alert rule routes return 501, same shape as secrets/telemetry above
	lb                      lbDeps                // zero value is valid: load balancer routes return 501
	iac                     iacDeps               // zero value is valid: lazily builds the in-process handler apply calls
	actionLinks             *alerting.ActionLinks // nil leaves the action link routes answering as off
	alertNoise              AlertNoise            // nil is valid: silence, maintenance window and alert history routes return 501
	alertDefaults           AlertDefaults         // nil is valid: default alert routes return 501
	alertDigestPreview      AlertDigestPreview    // nil is valid: preview returns 501
	inbox                   InboxStore            // nil is valid: notification inbox routes return 501
	attentionSend           attentionDelivery
	attentionReadFailures   atomic.Uint64
	statusPage              StatusPageStore // nil is valid: status page routes return 501 and the public page stays off
	statusView              StatusPageViewer
	incidents               IncidentStore // nil is valid: /api/v1/incidents answers 501 (APP_INCIDENTS_ENABLED off)
	incidentBodyMax         int
	statusSampler           *statuspage.Service
	statusHooks             *statuswebhook.Service // nil is valid: webhook routes return 501
	statusHooksStore        statuswebhook.Store
	bucketHooks             *bucketwebhook.Service // built on first use from the bucket store; nil answers 501
	bucketHooksOnce         sync.Once
	statusTemplates         statusTemplateStore
	statusLimiter           *apiRateLimiter
	subscribeLimiterOnce    sync.Once
	subscribeLimiterVal     *apiRateLimiter
	heartbeatMu             sync.Mutex
	heartbeatLimiter        *apiRateLimiter
	statusHost              statusHostCache
	sessions                *sessionStore
	mfaPending              *mfaPendingStore // always set, same "always present, not an Option" shape sessions itself has
	passkeyLogin            *loginLimiter
	setupTokenGuess         *loginLimiter       // failed setup-token guesses per client IP
	restorePreflightBusy    atomic.Bool         // one restore preflight at a time
	restorePreflightHTTP    *http.Client        // test seam; nil uses the guarded client
	tableRestores           tableRestoreRuns    // one-table restores of this process
	collation               collationState      // index rebuilds and checks of this process
	wakeTokenGuess          *loginLimiter       // failed wake-token guesses per client IP
	functionLimiter         functions.Limiter   // requests held per function while it wakes
	wakeWaiters             appsleep.WaiterGate // requests held per app while it wakes
	wakePageWaiters         appsleep.WaiterGate // page loads held, on their own lower limit
	wakeOtherWaiters        appsleep.WaiterGate // non page loads held with the waking screen off
	wakeWatches             wakeWatches         // one readiness poller per waking app
	devicePollLimit         *apiRateLimiter
	agentSignIn             agentSignInState
	dbRevealLimit           *apiRateLimiter
	emailRevealLimit        *apiRateLimiter
	mfaVerify               *loginLimiter // separate budget from logins above: brute-forcing a 6-digit code after a correct password is a distinct attack this must independently rate limit
	sessionTTL              time.Duration // 0 means "use defaultSessionTTL", set via WithSessionTTL
	trustRoot               TrustRootProbe
	volumeTransfers         volumeTransferGuard
	dataDir                 string // "" means "don't report disk usage", set via WithDataDir
	diskGuard               *diskguard.Guard
	hostPressure            *hostpressure.Guard
	scaleIn                 *nodescale.Worker // idle node scale-in, dry run only
	scaleInOnce             sync.Once
	imageGuard              *rollbackref.Guard // nil is valid: no rollback image protection or integrity routes
	pruneScan               func() hostdiag.PruneScan
	deviceFS                *dockerguard.DeviceFS // nil reads the host, see app_devices.go
	replicaPromoteDriver    ReplicaPromoteDriver  // nil answers a typed not-implemented error
	localNodeID             string                // "" means "not mesh-enabled", set via WithLocalNodeID; the one node HostDiskCollector/HostMemoryCollector's readings are real for
	meshZone                string                // "" means mesh DNS resolution is off, set via SetMeshZone; mirrors application.Controller's own meshZone, see GET /api/v1/apps/{name}/connections' own doc comment
	meshDatabaseZone        string                // "" means cross-node database connections are off
	readiness               ReadinessProbes
	pendingStages           func() []string
	meshSettings            meshSettingsState     // see mesh_settings.go
	serverProfile           serverProfileState    // see server_profile.go
	fixit                   fixitState            // see fixit.go
	buildPerf               BuildPerformanceStore // see build_performance.go
	buildQueue              buildQueueControl     // operator pause, drain and resume of new builds
	buildRunnerNodes        build.NodeSource      // nil: the runner list shows the control plane only
	elasticDemand           ElasticDemandSource   // nil: the elastic preview sees no demand
	elasticWorkerOnce       sync.Once
	elasticWorker           *elasticWorker
	elasticRowsOnce         sync.Once
	elasticRows             *elasticRowSource
	elasticRunners          ElasticRunnerSource                                           // nil: the elastic preview sees no elastic runners
	builderProber           BuilderProber                                                 // nil: builder test returns 501
	buildLoad               BuildLoadSource                                               // nil: the build center shows no live slot usage
	appBuildCache           AppBuildCacher                                                // nil: per app build cache routes return 501
	buildCacheNodes         BuildCacheResolver                                            // nil: build cache routes return 501
	buildRetrier            func(ctx context.Context, app, branch string) (string, error) // test seam, nil means TriggerScheduledDeploy
	restart                 restartState                                                  // see system_restart.go
	cpHealth                cpHealthState                                                 // see system_cp_health.go
	memAttribution          memoryAttributionCache                                        // see node_memory_attribution.go
	nodeOnb                 *nodeOnboardingState                                          // nil is valid: onboarding routes report that no agent has sent facts
	nodeHostReports         NodeHostReports                                               // nil is valid: remote rows keep the placed-services-only shape
	dockerGuard             DockerGuardController                                         // nil is valid: the docker guard routes report it as not configured
	diskUnused              diskUnusedState                                               // no host set: no unused disk space feed item
	dockerPinger            DockerPinger                                                  // nil is valid: a control plane started without one reports DockerConnected: false, same shape as secrets/telemetry/alertRules above
	images                  ImageLister                                                   // nil is valid: GET /apps/{name}/images returns an empty list, same shape as dockerPinger above
	containers              ContainerLister                                               // nil is valid: GET /api/v1/system/containers returns 501, same shape as execRuntime above
	hostMemory              func() (total, available int64, err error)                    // nil reads the real host; tests inject a fixed reading so advisor results do not depend on the machine's load
	diskHistory             DiskHistoryReader                                             // nil answers 501 on GET /system/disk/history
	dockerDiskUsage         DockerDiskUsager                                              // nil is valid: GET /system/status omits its docker_disk_usage field, same "optional signal, absence is not an error" shape as dockerPinger above
	imageInventory          ImageInventoryResolver                                        // nil: /api/v1/images routes return 501
	imageVerifyKey          *ecdsa.PublicKey
	imageVerifyMode         string
	imageSigGate            *imagesig.Gate // nil: only the boot policy applies
	imageVerifyIssue        string
	imageVerifyRequested    string
	imageVerifier           *imagelife.Verifier
	imageTrust              imageTrustState
	signerMu                sync.Mutex            // serializes trusted signer edits against the signature rule check
	dockerPruner            DockerPruner          // nil is valid: POST /system/prune returns 501, same shape as builder/secrets above
	orphanedVolumes         OrphanedVolumeManager // nil is valid: GET/POST /system/volumes/orphaned* return 501, same shape as dockerPruner above
	janitor                 *janitor.Engine       // nil is valid: /system/janitor* return 501, and the disk fix falls back to a plain prune
	janitorStore            janitor.Store         // set with janitor
	autopilot               *janitor.Autopilot    // built lazily over janitor
	autopilotOnce           sync.Once
	autopilotHooks          DiskAutopilotHooks
	nodeGuard               *nodeGuardState // nil is valid: node capacity routes return 501 and nothing is blocked
	nodePatchOnce           sync.Once
	nodePatch               *nodePatcher             // built lazily on first use; tests set it before the first request
	orphanReaper            *orphans.Reaper          // nil is valid: GET /system/orphans and POST /system/orphans/reap return 501
	orphanedContainers      OrphanedContainerManager // nil is valid: POST /system/containers/{name}/stop and .../remove return 501, same shape as orphanedVolumes above
	registryAuthTester      RegistryAuthTester       // nil is valid: POST /api/v1/registry-credentials/{id}/test returns 501, same shape as dockerPinger above
	teardownOpts            []application.Option
	deleteTimeout           time.Duration
	execRuntime             NodeRuntimeResolver      // nil is valid: POST /apps/{name}/exec returns 501, same shape as dockerPruner above
	models                  ModelService             // nil is valid: /api/v1/models routes return 501, see WithModels
	gpuHostDiagnoser        GPUHostDiagnoser         // nil is valid: doctor skips the detailed host GPU checks
	publishLocks            PublishLockStore         // nil disables publish locks, see WithPublishLocks
	deploySafety            DeploySafetyStore        // nil disables freeze windows, the stale-deploy guard and digest recording, see WithDeploySafety
	imageTagLister          imageupdate.TagLister    // nil reads tags straight from the registry over HTTP
	databaseLatest          dbupgrade.LatestResolver // caches the newest stable version per database engine
	imageResolver           docker.ImageResolver     // nil deploys image tags unresolved, see WithDeploySafety
	imageManifests          ImageManifestChecker     // nil saves image changes unverified, see WithImageCheck
	deployGate              DeployGateStore          // nil disables the gate timeline and rollback pins, see WithDeployGate
	deployGateDefaults      deploysafety.Effective
	reconcileNudger         ReconcileNudger      // nil is valid: a desired-state-changing handler just waits for the next resync tick instead of nudging, same "absence degrades, never errors" shape as dockerPinger above
	certs                   CertStore            // always set, part of the core Store interface: unlike dockerPinger/images this isn't an optional plug-in, every *store.DB already has it
	ingressSettings         IngressSettingsStore // always set, same "core Store interface, not an optional plug-in" shape as certs above: the settings row always exists (migrations/0023's own seeded row)
	dnsWatcher              *dnsstatus.Watcher   // built lazily from the store; nil when it cannot persist
	dnsWatcherOnce          sync.Once
	ctWatch                 ctWatchState
	domains                 DomainStore            // always set, same shape as ingressSettings above: service_domains is always queryable, empty is a valid, non-error result
	domainBasicAuth         DomainBasicAuthStore   // always set, same "core Store interface" shape as domains above
	domainBasicAuthSecrets  DomainBasicAuthSecrets // nil is valid: PUT/DELETE .../domains/{domain}/auth return 501, same shape as cloudflareTunnelSecrets above
	domainMaintenance       DomainMaintenanceStore // always set, same "core Store interface" shape as domainBasicAuth above; unlike it, no secrets dependency at all, so no nil/501 case
	domainTLSCert           DomainTLSCertStore     // always set, same "core Store interface" shape as domainBasicAuth above
	domainTLSCertSecrets    DomainTLSCertSecrets   // nil is valid: PUT/DELETE .../domains/{domain}/tls-cert return 501, same shape as domainBasicAuthSecrets above
	registryPushRotateLocks sync.Map               // app name to *sync.Mutex: one registry webhook rotation at a time per app
	registryPushLocks       sync.Map               // app name to *sync.Mutex: one registry push deploy in flight per app
	mailCertLocks           sync.Map               // app name to *sync.Mutex: one mail certificate install at a time per app
	domainWAF               DomainWAFStore         // always set, same "core Store interface" shape as domainMaintenance above; no secrets dependency either
	domainClientCerts       DomainClientCertStore
	domainAuthGate          DomainAuthGateStore // always set, core Store; the auth URL is not secret
	appKeys                 DomainAPIKeyStore
	appKeyMeter             *appkeys.Meter
	databaseAsk             *databaseAskDeps
	terminalRecording       *termrec.Recorder
	gate                    GateStore        // nil when the store lacks it: built-in gate requests fail closed
	gateSecret              string           // SetGate; empty refuses every gate check
	gateSettings            GateSettings     // SetGate; zero fields fall back to defaults
	gateEvents              gateEventCounter // coalesced gate events awaiting flush
	guestLimit              *apiRateLimiter  // guest link redemption, per client IP
	guestLimitOnce          sync.Once
	domainRedirect          DomainRedirectStore         // always set, same "core Store interface" shape as domainMaintenance above; no secrets dependency either
	domainSearchVisibility  DomainSearchVisibilityStore // always set, core Store
	domainLimits            DomainLimitsStore           // always set, core Store
	domainTuning            DomainTuningStore           // always set, core Store
	domainACME              DomainACMEChallengeStore    // per-host DNS-01 flag, domain_cutover_cert.go
	domainReach             DomainReachStore            // reach mode override and detection, domain_reach.go
	domainPolicy            domainPolicyDeps            // per-domain traffic controls, domain_policies.go
	cachePurges             CachePurgeStore             // purge history, cache_app.go
	edgeFW                  edgeFirewallDeps            // ingress firewall rules, settings and live engine, firewall_edge.go
	domainErrorPages        DomainErrorPagesStore       // always set, same "core Store interface" shape as domainWAF above; no secrets dependency either
	domainWellKnown         DomainWellKnownStore
	masterKeyRotator        MasterKeyRotator   // nil is valid: POST /system/master-key/rotate returns 501, same shape as domainBasicAuthSecrets above
	encryptionKeys          encryptionKeysDeps // SetEncryptionKeys; zero value makes the encryption-keys routes return 501
	secretBinder            SecretBinder       // nil is valid: the secrets binding routes return 501
	// masterKeyFilePath is where the currently active master key came
	// from on disk, "" if it was sourced from APP_MASTER_KEY instead
	// (see cmd/levelrail/main.go's loadSecretsManager). A successful
	// rotation rewrites this file so a restart picks up the new key
	// automatically; the env-var case has no such path and the rotation
	// response warns instead. Set via WithMasterKeyRotation.
	masterKeyFilePath string
	masterKeyWrapper  secrets.KeyWrapper
	// doctorMasterKeyRotationWarnAge overrides
	// defaultDoctorMasterKeyRotationWarnAge for the doctor's
	// master_key_rotation check. 0 means "use the default", set via
	// WithDoctorMasterKeyRotationWarnAge.
	doctorMasterKeyRotationWarnAge time.Duration
	// publicHost is APP_PUBLIC_HOST: the IP or hostname operators should
	// point a DNS record at to reach this control plane's embedded
	// ingress. "" means "not configured", set via WithPublicHost;
	// handleCheckDomain (domain_check.go) falls back to the request's own
	// Host header in that case, see advertisedHost's own doc comment.
	publicHost              string
	detectPublicIPs         func(context.Context) []string // nil uses ingress.DetectPublicIPs; tests stub it
	standaloneSafety        StandaloneSafety               // see WithStandaloneSafety
	publishedPortsMu        sync.Mutex                     // serializes published port admission through the save
	pdState                 previewDomainState             // preview domain locks and cached provider answers
	dcState                 domainConnectState             // Domain Connect discovery, flow rate limits and last results (ADR 091)
	standaloneResolver      standalone.Resolver            // nil uses net.DefaultResolver; tests stub it
	interfaceAddrs          func() ([]net.Addr, error)     // nil uses net.InterfaceAddrs; tests stub it
	dashboardListenAddr     string                         // APP_HTTP_ADDR, so the reverse proxy guide can build an upstream
	proxyIntegration        *proxyIntegrationDeps          // nil: managed proxy routes answer 501, see SetProxyIntegration
	httpsMu                 sync.Mutex
	httpsAttempts           []time.Time
	httpsStartedAt          time.Time
	httpsMaxAttemptsPerHour int
	httpsPendingTimeout     time.Duration
	acmeDefaultDirectory    string
	certLedger              certflow.Ledger
	reachProver             *certflow.Prover
	certWatchdog            *certflow.Watchdog
	certWatchdogOnce        sync.Once
	// publicHostSource is how publicHost was found; see WithPublicHostSource.
	publicHostSource string
	autoHosts        autoHostState // addresses automatic hostnames were served under
	// hstsEnabled sends Strict-Transport-Security when true. Defaults to
	// false: this control plane's own HTTP server never terminates TLS
	// itself (the embedded Caddy ingress does, see WithDashboardDial in
	// internal/reconcile/ingress), so it has no way to know from a
	// request alone whether the certificate a browser actually saw was a
	// trusted ACME one or the self-signed/internal-issuer default. HSTS
	// on a self-signed deployment removes the browser's "proceed anyway"
	// escape hatch on the next visit, turning a certificate warning into
	// a hard lockout, so this stays opt-in (APP_ENABLE_HSTS) rather than
	// inferred. Set via WithHSTS.
	//
	// This is the env-var half of HSTS's two knobs; ingress_settings.hsts_enabled
	// (the dashboard toggle, see hstsDBEnabled below) is the other. The
	// two are OR'd, never one overriding the other: a deployment that
	// already exports APP_ENABLE_HSTS keeps HSTS on across an upgrade
	// even though the new database column defaults to false, and an
	// operator can additionally turn HSTS on from the dashboard without
	// touching the environment. See securityHeadersMiddleware and
	// hstsDBOverrideMiddleware for where each half is applied.
	hstsEnabled bool
	// demo is non-nil only on the demo entrypoint (WithDemoMode).
	demo *demoState
	// hstsDBEnabled caches ingress_settings.hsts_enabled so the dashboard
	// toggle takes effect on the next request, not the next restart, the
	// same "no restart needed" expectation every other ingress setting
	// already gives an operator. Lazily populated by hstsEnabledFromDB on
	// first use (hstsDBLoaded) and kept fresh by
	// handleUpdateIngressSettings on every write, so the request hot path
	// never itself blocks on a database read.
	hstsDBEnabled atomic.Bool
	hstsDBLoaded  sync.Once
	hstsHostProbe hstsHostProbe
	// allowInsecureLogin disables the plain-HTTP login refusal (APP_ALLOW_INSECURE_LOGIN).
	allowInsecureLogin bool
	// lookupHost resolves a hostname's A/AAAA addresses for
	// handleCheckDomain; always non-nil, defaulted to defaultLookupHost
	// (a thin net.DefaultResolver.LookupHost wrapper) in NewRouter,
	// overridable in this package's own tests the same way fetch and
	// listBranches already are.
	lookupHost lookupHostFunc
	// publicLookup asks public resolvers directly; nil uses queryPublicResolvers (tests stub it).
	publicLookup func(ctx context.Context, host string) []resolverResult
	// dnsInspector queries public and authoritative DNS; nil builds one from env (tests stub its Exchange).
	dnsInspector    *dnsinspect.Inspector
	dnsFlushCommand func() string
	// domainChecks rate-limits handleCheckDomain's real DNS lookups per
	// domain; always non-nil, constructed in NewRouter.
	domainChecks *domainCheckCache
	// traffic holds the domain status memo, summary cache and doctor probes.
	traffic *trafficState
	// apiRateLimit is the general per-actor request budget requireAbility
	// enforces (api_rate_limit.go). nil is valid: NewRouter leaves it
	// unset, so existing tests and any embedder that never opts in see
	// unthrottled behavior, the same "nil is valid" shape secrets/
	// telemetry above already establish. cmd/levelrail/main.go is the one
	// place that enables it for the real running control plane, via
	// WithAPIRateLimit.
	apiRateLimit *apiRateLimit
	// webhookRateLimit throttles POST /api/v1/webhooks/github/{name}
	// (git_webhook.go), keyed per (client IP, app name) rather than
	// apiRateLimit's per-actor keying: that route is deliberately
	// unauthenticated (no session, token, or ability to key on), so IP
	// alone would let one abusive client exhaust every app's webhook
	// budget from a single source, and app name alone would let an
	// attacker spread requests across source IPs to dodge the limit.
	// nil is valid, the same "unset means unthrottled" shape apiRateLimit
	// above establishes. Set via WithWebhookRateLimit.
	webhookRateLimit *apiRateLimiter
	// webhookIPRateLimit is the same route's per-client-IP budget across all app names. nil means unthrottled.
	webhookIPRateLimit *apiRateLimiter
	// webhookGate caps inbound webhook handlers in flight across all senders (webhook_gate.go).
	webhookGate webhookGate
	// emailAttachMu keeps attaching a provider apart from changing or deleting one.
	emailAttachMu      sync.Mutex
	preflightLimitOnce sync.Once
	preflightLimit     *apiRateLimiter
	monitorTestOnce    sync.Once
	monitorTestLimit   *apiRateLimiter
	monitorTestMu      sync.Mutex
	monitorTestsOpen   map[string]int // caller to test probes in flight

	appEmailTestOnce  sync.Once
	appEmailTestLimit *apiRateLimiter
	// teamInviteMail caps mailed team invites per recipient and per team; built lazily.
	teamInviteMailOnce sync.Once
	teamInviteMail     teamInviteMailLimits

	// tokenRedeemRateLimit throttles the unauthenticated token-redeeming
	// routes (reset-password, invite accept) per client IP. nil means unthrottled.
	tokenRedeemRateLimit *apiRateLimiter
	// failedAuthLimit throttles failed bearer attempts per address and token prefix; built lazily by failedAuth.
	failedAuthLimit *apiRateLimiter
	failedAuthOnce  sync.Once
	// failedAuthAudit keeps the throttle audit row to one per address per minute.
	failedAuthAudit     *apiRateLimiter
	failedAuthAuditOnce sync.Once
	// devLoginToken is set only when dev token login passed its boot checks.
	devLoginToken string
	// fetchLatestRelease is handleGetUpdates' GitHub Releases lookup;
	// always non-nil, defaulted to defaultFetchLatestRelease in
	// NewRouter, overridable in tests the same way lookupHost is above.
	fetchLatestRelease fetchLatestReleaseFunc
	// updatesCache caches fetchLatestRelease's result; always non-nil,
	// constructed in NewRouter.
	updatesCache *updatesCache
	// updateSettings is the update_settings store surface (migrations/0258),
	// always set, same "core Store interface" shape as ingressSettings above.
	updateSettings UpdateSettingsStore
	// deployURLSettings is the deploy URL copies mode; nil when the store lacks it.
	deployURLSettings DeployURLSettingsStore
	// brandSettings is the stored brand edits; nil when the store lacks it.
	brandSettings BrandSettingsStore
	// accountSSHKeys is the account level SSH public keys; nil when the store lacks it.
	accountSSHKeys AccountSSHKeyStore
	// bootstrapScripts is the saved node bootstrap script library; nil when the store lacks it.
	bootstrapScripts BootstrapScriptStore
	// upgradeFetchers is the beta/edge channel lookup, defaulted to
	// upgrade.DefaultFetchers in NewRouter, overridable in tests the
	// same way fetchLatestRelease is above.
	upgradeFetchers upgrade.Fetchers
	// channelUpdatesCache caches upgradeFetchers' result for whichever
	// channel update_settings currently names; always non-nil,
	// constructed in NewRouter. Separate from updatesCache above so the
	// stable channel's existing cache/behavior stays untouched.
	channels            channelState
	channelUpdatesCache *upgrade.Cache
	// releaseHist lists recent releases and their schema versions for the
	// rollback view (updates_releases.go); always non-nil.
	releaseHist *releaseHistorySource
	// upgradeHistory is nil unless WithUpgradeHistory was applied.
	upgradeHistory UpgradeHistoryStore
	// schemaSource is nil unless WithReleaseSchemaSource was applied.
	schemaSource *releaseSchemaSource
	// selfUpgrade is nil unless WithSelfUpgrade was applied.
	selfUpgrade *selfUpgradeConfig
	// upgradeSchedule is nil unless WithUpgradeScheduling was applied;
	// upgradeSched is the scheduler UpgradeScheduler builds from it once.
	upgradeSchedule  *upgradeScheduleConfig
	upgradeSchedOnce sync.Once
	upgradeSched     *upgradesched.Scheduler
	// certExpiryWarningWindow overrides alerting.DefaultCertExpiryWarningWindow
	// for GET /api/v1/certificates's "expiring_soon" threshold, and for a
	// kind=cert_expiry alert rule's own evaluation (cmd/levelrail/main.go
	// passes the same resolved value to both). 0 means "use the
	// default", set via WithCertExpiryWarningWindow.
	certExpiryWarningWindow time.Duration

	certObservations            CertObservationSource
	certRenewalStalledThreshold time.Duration
	// nodeAlertThresholds are the same four kind-specific thresholds
	// cmd/levelrail/main.go passes to alerting.NewEngine, mirrored here so
	// GET /api/v1/nodes/{id} can live-evaluate one node's own current
	// alert_status via alerting.CheckNodeAlertStatus without waiting for
	// Engine's next tick. 0 means "use that kind's own default", set via
	// WithNodeAlertThresholds.
	nodeAlertThresholds nodeAlertThresholds
	// previewTTL overrides defaultPreviewTTL (preview_environments_sweep.go):
	// how long a preview environment can go without a webhook update
	// before SweepStalePreviewEnvironments tears it down as a fallback
	// for a missed pull-request-closed webhook delivery. 0 means "use
	// the default", set via WithPreviewTTL.
	previewTTL time.Duration
	// previewLimits caps live preview environments (WithPreviewLimits);
	// previewAdmitMu serializes the check-evict-save section that enforces it.
	previewLimits  PreviewLimits
	previewAdmitMu sync.Mutex
	// previewDeployLocks serializes deploys of the same preview.
	previewDeployLocks keyedLocks
	// previewPolicyLocks makes a policy change and the worker stop it asks for one step per app.
	previewPolicyLocks keyedLocks
	// previewClosing holds the row IDs a teardown is waiting to remove, so a running build stops early.
	previewClosing sync.Map
	// quotaMu makes a quota check and the create it guards one atomic step.
	quotaMu sync.Mutex
	// branchRefresher tracks the branch refreshes this process is working on.
	branchRefresher branchRefresher
	// previewDeploys tracks approval-triggered background deploys.
	previewDeploys sync.WaitGroup
	ciGate         atomic.Pointer[ciGateTracker]
	// previewStuckAfter is how long a preview may sit in deploying before the
	// orphan sweep marks it failed (WithPreviewStuckAfter).
	previewStuckAfter time.Duration
	staticOrphanGrace time.Duration
	// auditLogRetention overrides defaultAuditLogRetention
	// (audit_retention.go): how long an audit_log row survives before
	// PurgeOldAuditEntries removes it. 0 means "use the default", set via
	// WithAuditLogRetention.
	auditLogRetention time.Duration
	// webhookDeliveryRetention overrides defaultWebhookDeliveryRetention
	// (webhook_delivery_retention.go): how long a webhook_deliveries row
	// survives before PurgeOldWebhookDeliveries removes it. 0 means "use
	// the default", set via WithWebhookDeliveryRetention.
	webhookDeliveryRetention time.Duration
	// webhookFailedKeep and webhookFailedBodyBytes bound stored unsigned
	// deliveries (WithWebhookFailedDeliveryLimits); 0 means the defaults.
	webhookFailedKeep      int
	webhookFailedBodyBytes int
	// secretRotationWarnAge overrides defaultSecretRotationWarnAge
	// (secret_rotation.go): how old a secret's last-set value can get
	// before GET /apps/{name}/secrets, GET .../env/all, and the doctor's
	// stale_secrets check all flag it as due for rotation. 0 means "use
	// the default", set via WithSecretRotationWarnAge.
	secretRotationWarnAge time.Duration
	// staleSecretCounter is the surface the doctor's stale_secrets check
	// needs to count secrets due for rotation across every app and
	// shared-env scope in one query. nil is valid: that check reports
	// unknown, the same shape dbPinger's own absence produces for the
	// database check. Set via WithStaleSecretCounter.
	staleSecretCounter StaleSecretCounter
	// resourceRecommendationLookback overrides
	// defaultResourceRecommendationLookback for GET
	// /api/v1/apps/{name}/resource-recommendation's usage-history window.
	// 0 means "use the default", set via WithResourceRecommendationLookback.
	resourceRecommendationLookback time.Duration
	analysisReports                AnalysisReportStore // nil is valid: report routes return 501
	analysisRunner                 AnalysisRunner      // nil is valid: on-demand runs return 501 (APP_ANALYSIS_ENABLED off)
	// capacityForecastLookback overrides defaultCapacityForecastLookback
	// for GET /api/v1/nodes/{id}/capacity-forecast's usage-history
	// window. 0 means "use the default", set via
	// WithCapacityForecastLookback.
	capacityForecastLookback     time.Duration
	builder                      Builder                      // nil is valid: POST /apps/{name}/builds returns 501, same shape as secrets/telemetry/alertRules above
	gitPushStore                 GitPushStore                 // nil is valid: the push remote routes answer 501
	gitPush                      gitPushRuntime               // zero value is ready: limiters and per-app push locks
	sourceCache                  *sourcecache.Cache           //git mirror and git host health; never nil after NewRouter
	fetch                        fetchFunc                    // git source fetcher for handleTriggerBuild; always non-nil, defaulted to gitCheckout in NewRouter, overridable in this package's own tests
	listBranches                 listBranchesFunc             // remote branch lister for handleListGitBranches; always non-nil, defaulted to listRemoteBranches in NewRouter, overridable in this package's own tests
	importFiles                  func() importplan.FileSource // per-request repo file reader for handleImportPlan; defaulted in NewRouter, overridable in tests
	detect                       detectFunc                   // framework pre-flight detector for handleDetectFramework; always non-nil, defaulted to build.Detect in NewRouter, overridable in this package's own tests
	staticRootDir                string
	staticSites                  StaticSiteStore                 // always set, same "core Store interface, not an optional plug-in" shape as certs above
	backupTargets                BackupTargetStore               // always set, same "core Store interface" shape as certs/staticSites above: listing/getting/deleting a backup target needs no secrets configuration, only creating one does
	storage                      *StorageDeps                    // nil is valid: /api/v1/storage and /api/v1/log-archive routes return 501
	backupSecrets                BackupSecretsSetter             // nil is valid: POST /api/v1/backup-targets returns 501, same shape as secrets above
	registryCredentialMu         sync.Mutex                      // orders registry credential updates and deletes, so a password stays with its host
	backupTargetKeyMu            sync.Mutex                      // orders borrowing, switching and retiring backup target keys
	dataExport                   DataExportService               // nil is valid: export routes and GET /metrics return 501
	cleanup                      *cleanup.Center                 // nil is valid: /api/v1/cleanup returns 501
	eventWebhooks                EventWebhookService             // nil is valid: event webhook routes return 501
	webhookAttempts              WebhookAttemptStore             // nil answers 501 on /api/v1/webhook-deliveries
	ups                          UPSController                   // nil is valid: the UPS routes report disabled
	scheduledMaintenance         ScheduledMaintenanceStore       // nil is valid: scheduled maintenance routes return 501
	maintenanceBroadcaster       MaintenanceBroadcaster          // nil is valid: a change or end is saved without a notice
	nodeMaint                    *nodemaint.Manager              // nil is valid: node maintenance routes return 501
	registryCredentials          RegistryCredentialStore         // always set, same "core Store interface" shape as backupTargets above
	registryRefresher            RegistryTokenRefresher          // nil is valid: registry presets return 501
	registryCredentialSecrets    RegistryCredentialSecretsSetter // nil is valid: POST /api/v1/registry-credentials returns 501, same shape as backupSecrets above
	networkShares                NetworkShareStore               // always set, same "core Store interface" shape as registryCredentials above
	networkShareSecrets          NetworkShareSecretsSetter       // nil is valid: POST /api/v1/network-shares (for a cifs share) returns 501, same shape as registryCredentialSecrets above
	firewallRules                FirewallRuleStore               // always set, same "core Store interface" shape as backupTargets above
	appStreams                   AppStreamStore                  // always set, same "core Store interface" shape as firewallRules above
	firewallRequiredPorts        []int                           // defaults to firewall.DefaultRequiredPorts in NewRouter; WithFirewallRequiredPorts overrides with this instance's actually configured ports
	hostFirewallRun              firewallCommandRunner
	checklist                    goLiveChecklistState
	hostFirewallLookPath         func(string) (string, error)
	hostFirewallSSHPorts         []int
	exposure                     *exposure.Manager // nil is valid: /api/v1/firewall/exposure returns 501, see WithExposure
	exposureStore                ExposureStore
	exposureMu                   sync.Mutex    // orders trial, keep, confirm and remove on stored restrictions
	lanProbes                    lanProbeCache // recent open-network preview probes
	nasScanBusy                  atomic.Bool   // one network scan at a time
	nasSNMP                      NASSNMPStore
	deviceSNMP                   NetworkDeviceSNMPStore
	networkDevices               NetworkDeviceStore
	externalApps                 ExternalAppStore
	networkDeviceDial            func(context.Context, string, string) (net.Conn, error)
	nasDial                      synology.Dialer       // nil means a real SNMPv3 session
	privateNetworks              *PrivateNetworkConfig // nil is valid: /api/v1/private-networks returns 501, see WithPrivateNetworks
	dbAccess                     DatabaseAccessStore   // nil is valid: database users, temporary credentials and network controls return 501, see WithDatabaseAccess
	dbRotationStore              dbrotate.Store        // nil is valid: database password rotation routes return 501, see WithDatabasePasswordRotation
	dbRotationOnce               sync.Once
	dbRotationSvc                *dbrotate.Service
	dbAccessTTL                  dbaccess.TTLLimits
	backupHistory                BackupHistoryStore // always set, same "core Store interface" shape as backupTargets above: listing backup history needs no runner configuration, only triggering a new one does
	backupRunner                 BackupRunner       // nil is valid: POST /api/v1/databases/{name}/backups returns 501, same shape as backupSecrets above
	backupDownloader             BackupDownloader   // nil is valid: GET .../backups/{historyId}/download returns 501, same shape as backupRunner above
	restorePointBootOnce         sync.Once
	nodeWake                     NodeWakeStore // nil is valid: the wake routes return 501
	wakeDial                     wakeonlan.Dialer
	projectRestorePoints         ProjectRestorePointStore                                                            // nil is valid: the restore point routes return 501
	predeploySnapshots           PredeploySnapshotStore                                                              // nil is valid: the snapshot routes return 501 and deploys skip the snapshot step
	backupDeleter                BackupDeleter                                                                       // nil is valid: DELETE .../backups/{historyId} returns 501, same shape as backupDownloader above
	backupVerifications          BackupVerificationStore                                                             // always set, same "core Store interface" shape as backupHistory above: listing verification attempts needs no runner configuration, only triggering a new one does
	backupVerifier               BackupVerifier                                                                      // nil is valid: POST .../backups/{historyId}/verify returns 501, same shape as backupRunner above
	storageChecks                storageCheckState                                                                   // last storage check per target, in memory
	backupTargetHealth           BackupTargetHealth                                                                  // nil is valid: no backup target probe, no attention item
	backupTargetTester           BackupTargetTester                                                                  // nil is valid: POST /api/v1/backup-targets/{id}/test returns 501, same shape as registryAuthTester above
	restoreHistory               RestoreHistoryStore                                                                 // always set, same "core Store interface" shape as backupHistory above
	restoreRunner                RestoreRunner                                                                       // nil is valid: POST /api/v1/databases/{name}/restore returns 501, same shape as backupRunner above
	cloneRestoreHistory          CloneRestoreHistoryStore                                                            // always set, same "core Store interface" shape as restoreHistory above
	databaseMasker               dbmask.Executor                                                                     // nil is valid: anonymized branches return 501
	branchCloner                 BranchCloner                                                                        // nil is valid: creating or resetting a branch returns 501
	cloneRestoreRunner           CloneRestoreRunner                                                                  // nil is valid: POST /api/v1/databases/{name}/restore-as-new returns 501, same shape as restoreRunner above
	baseBackupHistory            BaseBackupHistoryStore                                                              // always set, same "core Store interface" shape as backupHistory above
	baseBackupRunner             BaseBackupRunner                                                                    // nil is valid: POST /api/v1/databases/{name}/base-backups returns 501, same shape as backupRunner above
	majorUpgrader                MajorUpgrader                                                                       // nil is valid: the major upgrade routes return 501
	dbUpgrader                   DatabaseUpgrader                                                                    // nil is valid: the database upgrade routes return 501
	dbVersions                   DatabaseVersionCatalog                                                              // nil is valid: the database version routes return 501
	majorUpgrades                MajorUpgradeStore                                                                   // always set, same "core Store interface" shape as pitrRestoreHistory
	pitrRestoreHistory           PITRRestoreHistoryStore                                                             // always set, same "core Store interface" shape as restoreHistory above
	walShipStatus                WALShipStatusSource                                                                 // nil is valid: "pitr status" omits wal_ship
	mysqlPITRRestoreRunner       MySQLPITRRestoreRunner                                                              // nil is valid: MySQL and MariaDB point-in-time restore returns 501
	mongoPITRRestoreRunner       MongoPITRRestoreRunner                                                              // nil is valid: MongoDB point-in-time restore returns 501
	pitrRestoreRunner            PITRRestoreRunner                                                                   // nil is valid: POST /api/v1/databases/{name}/pitr-restore returns 501, same shape as restoreRunner above
	serviceVolumeBackupHistory   ServiceVolumeBackupHistoryStore                                                     // always set, same "core Store interface" shape as backupHistory above
	serviceVolumeBackupSchedule  ServiceVolumeBackupScheduleStore                                                    // always set, same "core Store interface" shape as backupTargets above: reading a volume's schedule needs no runner configuration, only triggering a manual backup does
	composeDBBackups             ComposeDBBackupStore                                                                // nil when the store lacks compose backups: those routes return 501
	composeDBBackupRunner        ComposeDBBackupRunner                                                               // nil is valid: POST .../compose-db-services/{service}/backups returns 501
	composeDBRestoreRunner       ComposeDBRestoreRunner                                                              // nil is valid: the compose restore route returns 501
	serviceVolumeBackupRunner    ServiceVolumeBackupRunner                                                           // nil is valid: POST /api/v1/apps/{name}/volumes/{volume}/backups returns 501, same shape as backupRunner above
	serviceVolumeRestoreHistory  ServiceVolumeRestoreHistoryStore                                                    // always set, same "core Store interface" shape as restoreHistory above
	serviceVolumeRestoreRunner   ServiceVolumeRestoreRunner                                                          // nil is valid: POST /api/v1/apps/{name}/volumes/{volume}/restore returns 501, same shape as restoreRunner above
	volumeCloneRestoreHistory    VolumeCloneRestoreHistoryStore                                                      // always set, same "core Store interface" shape as cloneRestoreHistory above
	appVolumeMoves               AppVolumeMoveStore                                                                  // always set, same "core Store interface" shape as backupHistory above
	volumeCloneRestoreRunner     VolumeCloneRestoreRunner                                                            // nil is valid: POST /api/v1/apps/{name}/volumes/{volume}/restore-as-new returns 501, same shape as cloneRestoreRunner above
	deployAttempts               DeployAttemptStore                                                                  // always set, same "core Store interface" shape as certs/staticSites above
	probeAttempts                ProbeAttemptStore                                                                   // always set, same "core Store interface" shape as deployAttempts above
	probeHistory                 probeHistorySource                                                                  // nil serves an empty probe history
	reaper                       deployReaper                                                                        // ownership and age of running deploy attempts
	buildStartMu                 sync.Mutex                                                                          // serializes the running-attempt check and row insert in handleTriggerBuild
	templateUpgrades             templateUpgradeRuns                                                                 // bound to the store by NewRouter: in-flight and recorded template upgrade runs
	cancels                      *deploy.CancelRegistry                                                              // always set by NewRouter: in-flight deploys an operator can cancel
	startingDeploys              map[string]int                                                                      // guarded by buildStartMu: apps whose webhook deploy is fetching before its attempt row exists
	deployMaxConcurrent          int                                                                                 // 0 means unlimited, set via WithDeployMaxConcurrent
	deployLogStore               DeployLogQuerier                                                                    // nil is valid: a finished attempt's log route returns 501, same shape as secrets/telemetry/alertRules above
	deployLogTemplates           DeployLogTemplateStore                                                              // nil is valid: the why verdict then has no log clusters
	whyEmpty                     whyEmptyCache                                                                       // deploys whose why mining found nothing, so repeat reads stay cheap
	deployExits                  DeployExitStore                                                                     // nil is valid: exits are reported without their captured output
	trialKeeper                  TrialKeeper                                                                         // nil is valid: POST /apps/{name}/keep returns 501
	deployRecorder               *deploylog.Recorder                                                                 // nil is valid: an in-progress attempt's live tail returns 501, and handleTriggerBuild falls back to build.SlogProgress with no persisted log, same "not configured" shape as builder/telemetry above
	liveLogSlots                 atomic.Int64                                                                        // open live log streams, capped by logs.max_live_subscribers
	logBroadcaster               *telemetry.LogBroadcaster                                                           // nil is valid: GET /apps/{name}/logs/stream returns 501, same "not configured" shape as deployRecorder above
	deployNotifyTargets          DeployNotifyTargets                                                                 // nil is valid: deploy-notify-target routes return 501, same shape as alertRules above
	releaseCommits               func(ctx context.Context, app, fromSHA, toSHA string) ([]repolayout.Commit, string) // nil uses commitsForRange; tests inject commits
	deployNotifier               DeployNotifier                                                                      // nil is valid: recordPlainDeployAttempt/beginBuildDeployAttempt simply don't dispatch a deploy-outcome notification, same "optional signal, absence is not an error" shape as dockerPinger above
	deployAISummaries            DeployAISummaries                                                                   // nil is valid: the deploy AI summary routes return 501
	notificationChannels         NotificationChannels                                                                // nil is valid: notification-channel routes return 501, same shape as deployNotifyTargets above
	notificationChannelTester    NotificationChannelTester                                                           // nil is valid: the test-send routes return 501, same shape as deployNotifier above
	notificationDeliveries       NotificationDeliveryStore                                                           // nil is valid: the deliveries route returns 501, and test-send simply doesn't record history, same shape as notificationChannelTester above
	approvalChatNotifier         ApprovalChatNotifier                                                                // nil is valid: requestDeployApproval simply doesn't post an interactive chat message, same "optional signal, absence is not an error" shape as deployNotifier above
	pushSubscriptions            PushSubscriptions                                                                   // always set, same "core Store interface" shape as passkeys below: registering/listing/deleting a browser subscription needs no secrets configuration, only actually sending to one does
	pushVAPIDPublicKey           string                                                                              // "" means browser push is not configured on this control plane (no master key set), same nil-secretsManager hazard as every Secrets-flavored dependency
	gitSources                   GitSourceStore                                                                      // always set, same "core Store interface" shape as backupTargets above: listing/getting/deleting a git source needs no secrets configuration, only connecting one does
	buildHooks                   BuildHookStore                                                                      // always set, incoming build hook URLs
	buildHookLimiters            buildHookLimiters
	secretFilesHost              func() error // nil: docker.CheckSecretFilesHost, set by tests
	cspReports                   cspReports
	overviewSeen                 overviewSeen
	imageAutoUpdates             ImageAutoUpdateStore // always set, per-app registry auto-update opt-in
	forms                        FormsStore           // nil is valid: form routes return 501
	formsRT                      *formsRuntime
	functionTriggers             FunctionTriggerStore
	functionCfg                  functions.TriggerConfig
	functionKick                 func()
	functionQueue                FunctionQueueControl // nil: queue status and actions return 501
	functionWebhookLimit         *apiRateLimiter
	hookInbox                    webhookInboxState
	appSleep                     AppSleepStore           // always set, sleep-when-idle settings
	dataImports                  DataImportStore         // always set, live data copy status
	migrationHub                 MigrationHubStore       // always set, server migration hub sessions
	migrationVerify              MigrationVerifyStore    // always set, latest migration parity report
	verifyLive                   *verifyLive             // in-memory source credential of the last parity check
	migrationAgent               MigrationAgentService   // nil until the control plane registers the migration agent service
	migrationChecklists          MigrationChecklistStore // always set, per-app cutover checklists
	appImports                   AppImportStore          // always set, guided app import sessions
	appImportLive                *appImportState         // in-memory source tokens and discoveries
	usageCost                    usageCostState          // cost showback rollup lock and live-day cache, zero value ready
	hubState                     *hubState               // in-memory source passwords and running sessions
	advisor                      *advisorCache           // resource advisor findings, cached for a short TTL
	externalDatabases            ExternalDatabaseStore   // always set, databases connected but not run
	hostConfig                   *hostconfig.Service     // nil is valid: server config routes return 501
	outages                      *outage.Watcher         // nil: outage reports return 501
	serverAccounts               *hostactions.Accounts   // nil: login review reports unsupported
	threats                      *threat.Service         // nil: threat scan reports unsupported
	syslog                       *syslogin.Server        // nil: the receiver status is empty
	logPatterns                  *logPatternState        // nil: log pattern routes return 501
	gpuRunner                    gpu.Runner              // nil: no per container GPU view
	gpuContainers                ContainerNamer
	wallboard                    *wallboardState       // nil: wall board routes return 501
	providerStatus               *providerStatusState  // nil: provider status reports off
	transfer                     *transfer.Service     // nil: transfer routes return 501
	deviceConfigs                *deviceconfig.Service // nil is valid: device config routes return 501
	externalDBBackups            ExternalDBBackupStore // nil is valid: external backup routes return 501
	externalDBBackupRunner       ExternalDBBackupRunner
	dnsResolver                  datamigrate.Resolver                                  // nil means the real resolver
	migrationProber              *datamigrate.Prober                                   // nil means the real network, set in tests
	sleepPortWake                appsleep.PortWaker                                    // nil disables port wake in the sleep routes
	napReclaimCheck              func() string                                         // nil reports nothing about nap reclaim
	serverLinks                  *link.Connector                                       // nil answers that linking is unavailable
	sleepActivity                SleepActivity                                         // nil falls back to the stored idle baseline
	wakeToken                    string                                                // empty disables the wake hook
	canaries                     CanaryStore                                           // always set, in-flight canary releases
	splitStore                   SplitTestStore                                        // nil disables split testing routes
	receiptSigner                deployreceipt.Signer                                  // nil leaves deploy receipts unsigned
	anchorKey                    *auditanchor.KeyInfo                                  // nil is valid: GET anchor-key then answers 404 (no master key, so no signing key)
	anchorStatus                 func(context.Context) auditanchor.Status              // nil is valid: GET anchor-status then reports the export as off
	scheduleScan                 schedulescan.Source                                   // nil is valid: the schedule never runs doctor check then reports unknown
	candidates                   DeployCandidateStore                                  // always set, versions on trial at a private address
	canaryBuilds                 sync.Map                                              // app name to the *canaryBuild this process runs
	candidateBuilds              sync.Map                                              // candidate id to the cancel func of the start this process runs
	canaryProgress               CanaryProgress                                        // nil is valid: GET canary then omits the live stage comparison
	dbQueries                    DatabaseQueryStore                                    // always set, console history and saved queries
	sqlRunner                    atomic.Pointer[sqlScheduler]                          // nil while the scheduled SQL loop is not running
	dbAudit                      *dbaudit.Writer                                       // nil until WithDatabaseAudit; explorer audit stays off then
	dbAuditStore                 DatabaseStatementAuditStore                           // always set, GET /databases/{name}/audit
	githubActions                AppGitHubActionsStore                                 // always set, per-app GitHub Actions report settings
	ciTrusts                     CIOIDCTrustStore                                      // always set, CI OIDC trusts
	ciVerifier                   CIIDTokenVerifier                                     // nil uses the GitHub Actions OIDC verifier
	scheduledDeploys             ScheduledDeployStore                                  // always set, same shape as appSchedules
	prCommentCommands            PRCommentCommandStore                                 // always set, comment ids already handled
	prCommands                   *prCommentState                                       // nil unless WithPRCommentCommands: the feature is then off
	appSchedules                 AppScheduleStore                                      // always set, same "core Store interface" shape as gitSources above
	resolveBranchSHA             resolveBranchSHAFunc                                  // remote branch head resolver for TriggerScheduledDeploy; always non-nil, defaulted to resolveRemoteBranchSHA in NewRouter, overridable in this package's own tests, the same "seam, not an interface" shape listBranches above already uses
	previewEnvironments          PreviewEnvironmentStore                               // always set, same "core Store interface" shape as gitSources above: listing/tearing down a preview needs no extra secrets configuration, deploying a new one reuses gitSourceSecrets/gitSourceFetch/builder already above
	gitSourceSecrets             GitSourceSecrets                                      // nil is valid: PUT /apps/{name}/git-source and the git-push webhook route both return 501, same shape as backupSecrets above
	gitSourceFetch               gitSourceFetchFunc                                    // git-source fetcher for handleGitPushWebhook; always non-nil, defaulted to gitCheckoutWithToken in NewRouter, overridable in this package's own tests, the same "seam, not an interface" shape fetch/listBranches above already use
	githubAppPublicProbe         func(ctx context.Context, apiBase, slug string) *bool // nil: real GitHub probe; tests inject
	appVisibility                appVisibilityCache
	githubApp                    GitHubAppStore           // always set, same "core Store interface" shape as backupTargets/certs above: the connection row/its absence is always queryable, no secrets configuration needed just to read status
	security                     SecurityStore            // always set, security center policy, alerts and token hygiene
	sec                          *securityState           // always set
	prFiles                      prFilesFunc              // nil asks the forge; tests serve a fake list
	repoLayoutSource             repoLayoutSourceFunc     // nil uses defaultRepoLayoutSource; tests serve a fake tree
	repoPreview                  repoPreviewState         // lazily built repository preview builder
	gitCommits                   *gitCommitsCache         // brief provider-side cache for the deploy sheet's commits list
	suspectGit                   suspectGitCache          // provider answers behind the error suspects panel
	gitConn                      gitConnectionStore       // nil is valid: provider connection health is then not recorded
	gitRel                       gitReliabilityStore      // nil is valid: webhook registration and poll bookkeeping are then not recorded
	retryRegistryNext            map[string]time.Time     // guarded by gitEnqueueMu: when the last automatic retry per registry host is due
	gitEnqueueMu                 sync.Mutex               // serializes the dedupe check and enqueue of a git head, so a webhook and the poller never both queue one commit
	lostImageNoted               sync.Map                 // app and image refs already given a not-rebuilt event this process
	gitOAuthLocks                gitOAuthLocks            // per-provider mutexes serializing OAuth token refresh
	repoCache                    *repolist.Cache          // always set: per-connection repository list cache behind every git repo picker
	backupProtection             BackupProtection         // nil is valid: backup health, drill, policy and restore-to routes return 501
	backupProtectionStore        BackupProtectionStore    // nil is valid, same as backupProtection above
	upgradeRehearsals            UpgradeRehearser         // nil is valid: upgrade rehearsal routes return 501
	runCancels                   RunCanceler              // nil is valid: the backup, restore and drill cancel routes return 501
	cutover                      cutoverService           // in-memory cutover workers, zero value is ready
	takeover                     takeoverService          // port takeover test seams, zero value is ready
	githubAppSecrets             GitHubAppSecrets         // nil is valid: every github-app route that needs it (register/start, callback, installed, repos, branches) returns 501, same shape as backupSecrets above
	githubAppClient              GitHubAppClient          // always set (NewRouter defaults it to a real *githubapp.Client, which needs no configuration to construct), overridable in this package's own tests the same way fetch is
	gitWriteback                 gitWritebackConnector    // nil means the connected GitHub App; tests inject a fake provider
	githubAppState               *pendingState            // always set (NewRouter constructs one unconditionally); purely in-memory bookkeeping, see pendingState's own doc comment
	githubAppManifestConfig      githubapp.ManifestConfig // always set, defaulted to githubapp.DefaultManifestConfig() in NewRouter, overridable via WithGitHubAppManifestConfig: the permissions/events a fresh App registration requests
	gitConns                     GitConnectionsStore      // always set: GitLab, Bitbucket and Gitea connections, many per provider
	tokenState                   tokenStateBook           // reminder levels and pending rotation revocations
	gitConnSecrets               GitConnSecrets           // nil is valid: every git connection route that needs it returns 501
	gitConnState                 *pendingState            // always set; in-memory OAuth CSRF state carrying the connection id of each attempt
	gitAccountTried              sync.Map                 // connection ids whose account lookup was already attempted this process
	githubUser                   GitHubUserClient
	githubDeviceFlows            githubDeviceFlows
	gitlabAppClient              GitLabAppClient         // always set (NewRouter defaults it to a real *gitlabapp.Client), overridable in this package's own tests
	oauthSettings                OAuthSettingsStore      // always set, same "core Store interface" shape as ingressSettings above: both provider rows always exist (migrations/0035's own seeded rows)
	oauthIdentities              OAuthIdentityStore      // always set, same shape as oauthSettings above
	oauthSecrets                 OAuthSecrets            // nil is valid: every /auth/oauth/... sign-in route and PUT /settings/oauth/{provider} return 501/501, same "not configured" shape as gitSourceSecrets above
	oauthState                   *oauthStateStore        // built in NewRouter unconditionally, the same "always present, not an Option" shape sessions itself has
	oauthClientFactory           oauthClientFactory      // defaulted to defaultOAuthClientFactory in NewRouter, overridable in this package's own tests, the same "seam, not an interface" shape fetch/listBranches/gitSourceFetch above already use
	emailSettings                EmailSettingsStore      // always set, same shape as ingressSettings above
	emailProviders               EmailProviderStore      // always set, same shape as emailSettings above
	emailSecrets                 EmailSecretsStore       // nil is valid: PUT /api/v1/settings/email returns 501
	trafficExport                TrafficExportStore      // always set, same shape as emailProviders above
	trafficExportSecrets         TrafficExportSecrets    // nil is valid: sink writes return 501, same shape as emailSecrets
	trafficExporter              TrafficExporter         // nil is valid: status and test return 501
	emailDeliveries              EmailDeliveryStore      // nil is valid: the delivery log endpoints return empty results
	emailDNS                     maildns.DNSLookup       // nil means the system resolver; overridable in tests
	observability                ObservabilityStore      // always set, same shape as emailSettings above
	cloudflareTunnel             CloudflareTunnelStore   // always set, same shape as emailSettings above
	cloudflareTunnelSecrets      CloudflareTunnelSecrets // nil is valid: PUT/DELETE /api/v1/settings/cloudflare-tunnel return 501, same shape as emailSecrets above
	tailscale                    TailscaleStore
	tailscaleSecrets             TailscaleSecrets                                           // nil is valid: changing the connection returns 501
	cloudflareDNS                CloudflareDNSStore                                         // always set, same shape as cloudflareTunnel above
	cloudflareDNSSecrets         CloudflareDNSSecrets                                       // nil is valid: PUT/DELETE /api/v1/settings/cloudflare-dns return 501, same shape as cloudflareTunnelSecrets above
	route53DNS                   Route53DNSStore                                            // always set, same shape as cloudflareDNS above: a second, independent ACME DNS-01 provider, not a replacement
	route53DNSSecrets            Route53DNSSecrets                                          // nil is valid: PUT/DELETE /api/v1/settings/route53-dns return 501, same shape as cloudflareDNSSecrets above
	cloudflareInventory          cloudflarehub.InventoryStore                               // nil is valid: the inventory routes return 501
	cloudflareHub                CloudflareHubService                                       // nil is valid: /api/v1/cloudflare returns 501 and the DNS fallback is off
	sandboxHub                   *sandbox.Service                                           // nil is valid: /api/v1/sandbox returns 501
	hetznerHub                   HetznerHubService                                          // nil is valid: /api/v1/hetzner returns 501
	awsHub                       AWSHubService                                              // nil is valid: /api/v1/aws returns 501
	digitalOceanHub              DigitalOceanHubService                                     // nil is valid: /api/v1/digitalocean returns 501
	cloudflareDNSTokenResolver   CloudflareDNSTokenResolver                                 // nil is valid: dns-records routes return 501, same shape as cloudflareDNSSecrets above but resolves the plaintext token instead of just checking presence
	route53DNSCredentialResolver Route53DNSCredentialResolver                               // nil is valid: dns-records routes return 501, same shape as cloudflareDNSTokenResolver above
	dnsVerifyProvider            func(name string) dnszones.Provider                        // nil outside tests: a client is built from the submitted credential
	dnsTokenStore                DNSTokenStore                                              // DigitalOcean, Hetzner and Azure DNS enabled flags
	dnsTokenSecrets              DNSTokenSecrets                                            // nil is valid: PUT/DELETE /api/v1/settings/dns-providers return 501
	dnsTokenProvider             func(name, credential string) (dnszones.Provider, error)   // test seam, defaults to dnszones.NewTokenProvider
	googleCloudDNS               GoogleCloudDNSStore                                        // always set, same shape as route53DNS
	googleCloudDNSSecrets        GoogleCloudDNSSecrets                                      // nil is valid: PUT/DELETE /api/v1/settings/google-cloud-dns return 501 and records stay unavailable
	googleCloudDNSProvider       func(serviceAccountJSON string) (dnszones.Provider, error) // test seam, defaults to dnszones.NewGoogleCloud
	dnsRecordManager             dnsRecordManagerFunc                                       // always set, defaulted to rt.resolveDNSRecordManager below, overridable in this package's own tests, the same "seam, not an interface" shape lookupHost already uses
	dnsRecordStatus              dnsRecordStatusFunc                                        // always set, defaulted to defaultDNSRecordStatus below, overridable in this package's own tests so none of them perform a real DNS query
	domainAuto                   domainAutoSeams                                            // zero value uses the real DNS provider, TLS and HTTP probes; tests replace single funcs
	autoDNS01                    autoDNS01Cache                                             // public address and zone answers reused between reconcile passes
	dnsZoneProviders             dnsZoneProvidersFunc                                       // nil uses rt.resolveDNSZoneProviders (dns_zones.go); tests swap in fakes
	dnsQuerier                   dnszones.Querier                                           // nil uses a real miekg/dns querier; tests swap in a fake
	dnsNS                        dnsNameserverState                                         // lazy delegation checker, registrar lookup and demo zones (dns_zones_delegation.go)
	registry                     RegistryStore                                              // always set, same shape as cloudflareTunnel above
	registryTokenActive          func() bool                                                // true while the registry runs token auth, so the htpasswd login no longer works
	registryToken                *build.RegistryTokenService                                // nil answers 501 on the registry token route
	registrySecrets              RegistrySecrets                                            // nil is valid: PUT/DELETE /api/v1/settings/registry return 501, same shape as cloudflareTunnelSecrets above
	secretConns                  SecretConnectionService                                    // nil until boot wires it: reads return an empty list, writes 501
	k8sDeploymentRows            K8sDeploymentRows                                          // nil when the store lacks deployment tables: routes return 501
	trackingRows                 TrackingStore                                              // nil when the store lacks tracking tables: routes return 501
	k8sClusterRows               K8sClusterRows                                             // nil when the store lacks cluster tables: routes return 501
	k8sRelay                     K8sRelayOpener                                             // nil until boot wires the agent server: agent clusters report offline
	cloudConnRows                cloudconn.Rows                                             // nil when the store lacks cloud connections: routes return 501
	cloudProviders               cloudconn.Registry                                         // nil means the built-in not-implemented providers
	vault                        VaultSettingsStore                                         // always set, same shape as cloudflareTunnel above
	vaultSecrets                 VaultSecrets                                               // nil is valid: PUT/DELETE /api/v1/settings/vault return 501, same shape as cloudflareTunnelSecrets above
	registryCatalog              RegistryCatalogClient                                      // always set (NewRouter defaults it to a real *registrycatalog.Client, which needs no configuration to construct), overridable in this package's own tests the same way githubAppClient is
	registryCatalogExternal      RegistryCatalogClient                                      // guarded client for operator-supplied registry addresses; nil falls back to registryCatalog (tests)
	registryCatalogSecrets       RegistryCatalogSecrets                                     // nil is valid: GET /api/v1/registry/repositories and /api/v1/registry/tags return 501, same shape as registrySecrets above
	dockerHubTagCache            dockerHubTagCache                                          // zero is valid: in-memory tag picker results
	dockerHubClient              DockerHubClient                                            // always set (NewRouter defaults it to a real *dockerhub.Client, unauthenticated so no secrets wiring needed), overridable in this package's own tests the same way registryCatalog is
	emailSender                  email.Sender                                               // nil is valid: forgot-password still returns its generic success response
	dnsAuthority                 dnsAuthorityDeps                                           // zero is valid: the who-answers check uses the system resolver and host addresses
	mail                         mailState                                                  // zero is valid: the /api/v1/mail routes return 501 and system mail uses built-in templates
	sessionLinkTokens            SessionLinkTokenStore                                      // always set, same shape as passwordResetTokens above
	forgotPasswordByIP           *loginLimiter                                              // per-IP forgot-password budget, distinct from logins above
	forgotPasswordByEmail        *loginLimiter                                              // per-(IP,email) forgot-password budget; both this and forgotPasswordByIP must allow a request
	loginLinks                   LoginLinkStore                                             // nil when the store lacks it: login links then read as off
	auditLog                     AuditStore                                                 // always set, same "core Store interface" shape as backupTargets/certs above: requireAbility's audit hook (auth.go) writes through this on every request, GET /api/v1/audit-log (audit.go) reads through it
	stopFixes                    stopRuns                                                   // fix and check runs of forced stops
	scheduledTasks               ScheduledTaskStore                                         // always set, same "core Store interface" shape as backupTargets above: CRUD on a scheduled task needs no runner configuration, only actually running one does
	idempotency                  IdempotencyStore                                           // nil when the store lacks it: Idempotency-Key is then ignored
	jobsMaxPerApp                int                                                        // 0 means defaultJobsMaxPerApp
	debugCopySweep               debugCopySweeper                                           // timer that removes expired debug copies
	scheduledTaskRunner          ScheduledTaskRunner                                        // nil is valid: POST .../scheduled-tasks/{id}/run returns 501, same shape as backupRunner above
	preview                      PreviewService                                             // nil is valid: preview routes return 501 (SetPreview)
	baseImages                   BaseImageService                                           // nil is valid: base image routes return 501 (SetBaseImages)
	buildAttestations            BuildAttestationStore                                      // nil is valid: the attestation route returns 501
	supplyChain                  SupplyChainService                                         // nil is valid: supply chain routes return 501 (SetSupplyChain)
	secretScan                   SecretScanService                                          // nil is valid: secret scan routes return 501 (SetSecretScan)
	pipelineStore                PipelineStore                                              // nil is valid: pipeline routes return 501 (WithPipelines)
	pipelineRunner               PipelineRunner                                             // nil is valid: run/cancel/rerun return 501
	pipelineExtras               PipelineExtraStore                                         // nil is valid: artifact and webhook trigger routes return 501
	artifactRetention            ArtifactRetentionStore                                     // nil is valid: the per-project artifact routes return 501
	imageSigning                 ImageSigningStore                                          // nil is valid: the image signing routes return 501
	imageSigRegistry             func(image string) (imagesig.Registry, error)              // nil uses the HTTP registry client; tests set it
	pipelineArtifactFiles        PipelineArtifactFiles                                      // nil is valid: artifact downloads return 501
	artifactPreview              artifactPreviewLimits                                      // zero values mean the defaults
	pipelineWebhookMaxBody       int64                                                      // inbound pipeline webhook body cap in bytes, 0 means the default
	pipelineWebhookKeep          int                                                        // deliveries kept per pipeline, 0 means the default
	pipelineEvents               PipelineEvents                                             // nil is valid: git events start no pipelines
	forgeDeployments             ForgeDeploymentStore                                       // nil is valid: app deploys are not reported to git forges
	pipelineCacheVolumes         PipelineCacheVolumes                                       // nil is valid: cache volume routes return 501
	pipelineStepCache            pipeline.StepCache                                         // nil is valid: step cache routes return 501
	pipelineSync                 *pipelineSyncWiring                                        // nil is valid: pushes do not sync pipeline files and the sync routes return 501
	oidcJWKS                     OIDCJWKSProvider                                           // nil is valid: GET /.well-known/jwks.json returns 404, no pipeline job can mint an oidc token either (internal/pipeline.Config.OIDCIssuer is left unset by cmd wiring in that case)
	oidcJWKSLimiter              *apiRateLimiter                                            // per-IP budget for the unauthenticated JWKS endpoint, set alongside oidcJWKS
	oidcIssuerURL                string                                                     // "" means not configured, set alongside oidcJWKS via SetOIDCManager
	oidcRotator                  OIDCKeyRotator                                             // nil is valid: POST /pipelines/oidc/rotate-key returns 501
	featureFlags                 FeatureFlagStore                                           // always set, same "core Store interface" shape as scheduledTasks above
	dashboards                   DashboardStore                                             // nil when the backing store lacks custom dashboards
	benchmarks                   BenchmarkStore                                             // nil when the backing store lacks benchmark runs
	chaosResults                 ChaosStore                                                 // nil when the backing store lacks chaos results
	searchOnce                   sync.Once
	searchSvc                    *search.Service                  // built lazily by searchService, see search.go
	tags                         TagStore                         // always set, same "core Store interface" shape as scheduledTasks above: tags/app_tags always exist, empty is a valid, non-error result
	appIntegrations              AppIntegrationStore              // always set, same "core Store interface" shape as scheduledTasks above: attaching/listing needs no secrets configuration, only storing a field value does (rt.secrets, checked in handleAttachAppIntegration)
	bitbucketAppClient           BitbucketAppClient               // always set (NewRouter defaults it to a real *bitbucketapp.Client), overridable in this package's own tests
	giteaAppClient               GiteaAppClient                   // always set (NewRouter defaults it to a real *giteaapp.Client), overridable in this package's own tests
	bitbucketServerClient        BitbucketServerClient            // always set, overridable in this package's own tests
	azureDevOpsClient            AzureDevOpsClient                // always set, overridable in this package's own tests
	setupGuide                   SetupGuideStore                  // nil unless the store implements it: /api/v1/setup/guide routes return 501
	onboarding                   OnboardingStore                  // always set, same "core Store interface, not an optional plug-in" shape as ingressSettings above: the row always exists (migrations/0067's own seeded row)
	dbPinger                     DBPinger                         // nil is valid: GET /system/doctor reports its database check as unknown, same shape as dockerPinger above
	doctorDiskWarningBytes       int64                            // 0 means "use defaultDoctorDiskWarningBytes", set via WithDoctorDiskWarningBytes
	ingressPortOwner             IngressPortOwner                 // nil is valid: GET /system/doctor's port checks can't tell this control plane's own ingress apart from another process, same "can't check further, don't guess" shape as dbPinger above
	doctorHTTPPort               int                              // 0 means "use defaultDoctorHTTPPort (80)", set via WithDoctorIngressPorts
	ingressHTTPSListenAddr       string                           // set via WithIngressListenAddr
	ingressBoundPorts            func() (httpPort, httpsPort int) // live bound ports, set via WithIngressBoundPorts
	certCacheReset               func(ctx context.Context) error  // set via WithCertCacheReset
	certReset                    certResetGate
	doctorHTTPSPort              int                  // 0 means "use defaultDoctorHTTPSPort (443)", set via WithDoctorIngressPorts
	webhookBodies                webhookBodySeen      // recent signed webhook bodies, replay guard
	ciRunners                    ghrunner.Pool        // single use CI runner jobs, zero value is ready
	ciRunnersRecovery            ciRunnerRecovery     // see ci_runners_recover.go
	lanDNS                       lanDNSState          // see lan_dns.go
	lanNames                     lanNamesState        // see lan_names.go
	ddnsMgr                      *ddns.Manager        // nil serves 501 on /settings/ddns
	heartbeatSvc                 *heartbeat.Service   // nil serves 501 on /settings/heartbeat
	jobPings                     *heartbeat.JobPinger // nil rejects per-job heartbeat URLs
	monitorsMu                   sync.RWMutex
	monitors                     MonitorService            // nil is valid: monitor routes return 404 (monitors setting off)
	parkedRetention              parkedRetentionState      // last retention run, for the dry run's next_run
	appSummaryCache              summaryCache              // live restarts and db size for the apps list
	announcementsState           announcementsHolder       // lazily built poller for the signed announcement feed
	addonsState                  addonsHolder              // lazily built add-on store, rebuilt when its limits change
	runtimeSettings              *runtimesettings.Service  // nil only in unit tests of other packages; nil serves env then default
	accountMail                  accountMailState          // zero value works
	undoTracker                  *application.DrainTracker // nil leaves instant_undo off the app read
	undoConfig                   instantundo.Config
	pipelineProg                 pipelineProgress
	containerChanges             singleflight.Group // one diff per container at a time
	unsaved                      unsavedState       // cached checks and keep runs; zero value works
	appliances                   applianceState     // last appliance reads for the attention feed
	composeMoveCancels           sync.Map           // app id to the cancel of its running stack move
	languageVersions             languageState      // cached versions and hourly provider caps; zero value works
	settle                       settleGate
	changes                      changeBus            // topic nudges for GET /api/v1/events/changes; the zero value is ready
	webhookDeliveries            WebhookDeliveryStore // always set, same "core Store interface" shape as deployAttempts above
	policies                     PolicyStore          // always set, same "core Store interface" shape as certs above: iam_policies/iam_policy_attachments always exist, empty is a valid, non-error result
	deviceFlow                   *apiRateLimiter      // per-IP device-login-start token bucket
	instance                     InstanceStore
	instanceLimit                *apiRateLimiter // per-IP budget for the public identity endpoint
	instanceMemo                 *instanceCache
	loginCodes                   LoginCodeStore      // always set, sign in with a code, new-device approval, trusted devices
	codeLogin                    *codeLoginState     // always set, limiters and in-memory plaintext codes
	newDeviceApproval            bool                // off unless WithNewDeviceApproval turns it on
	approvalSessionsOverride     approvalSessions    // nil uses libSessions; tests inject failures
	deviceNotifier               DeviceLoginNotifier // nil is valid: no outbound notice for a waiting CLI login
	deviceNotices                deviceNoticeGate
	deviceExpiryNotices          deviceNoticeGate
	publicDashboardURL           string              // configured dashboard base URL for notice links; empty means no link
	hookRuns                     HookRunStore        // always set, same "core Store interface" shape as policies above: service_hook_runs always exists, empty is a valid, non-error result
	deployApprovals              DeployApprovalStore // always set, same "core Store interface" shape as hookRuns above: deploy_approvals always exists, empty is a valid, non-error result
	deployApprovalTTL            time.Duration       // 0 means "use defaultDeployApprovalTTL", set via WithDeployApprovalTTL
	invites                      InviteStore         // always set, same "core Store interface" shape as passwordResetTokens above
	inviteTTL                    time.Duration       // 0 means "use defaultInviteTTL", set via WithInviteTTL
	agents                       AgentStore          // always set: AI agent identities (agents.go)
	aiControl                    AIControlStore      // always set: the AI control gate (ai_control_gate.go) and /settings/ai-control routes
	aiControlCache               aiControlCache      // short lived per process copy of the AI control row, invalidated on PUT
	aiChat                       AIChatStore         // always set, same "core Store interface" shape as backupTargets above
	aiVault                      AIVault             // nil is valid: the ai-assistant routes return 501
	aiUsage                      AIUsageStore        // nil is valid: GET /api/v1/ai/usage returns 501
	aiEngine                     AIEngine            // nil is valid: every /api/v1/ai/... session route returns 501, same shape as builder above
	aiTurns                      aiTurnRegistry      // live per-turn assistant tokens, keyed by token id

	roles RoleStore
	// sso is the platform side of SAML and SCIM; nil answers 501 (sso_glue.go).
	sso         SSOStore
	samlFlows   *samlFlowStore
	scimLib     http.Handler
	samlLimiter *apiRateLimiter
	// ssoTests holds test logins of OAuth providers; ssoRouteLimiter limits domain routing.
	ssoTests        *ssoTestStore
	ssoRouteLimiter *apiRateLimiter

	publicBucketLimiter     *apiRateLimiter
	publicBucketLimiterOnce sync.Once
	scimLimiter             *apiRateLimiter
	scimTokenLimiter        *apiRateLimiter
	// accessPolicy enforces per-team session policy in accessPolicyMiddleware.
	accessPolicy  AccessPolicyStore
	policyTouches *touchCache
	// policyCapChecks throttles the per-user session cap check per session.
	policyCapChecks *touchCache
	// mesh is this node's live network.Mesh handle (GET /api/v1/mesh's
	// real, UAPI-backed half). nil is valid: APP_MESH_ENABLED defaults
	// off (cmd/levelrail/mesh.go's own doc comment), and the route
	// returns 501 rather than a nil-pointer panic, the same "not
	// configured, not broken" shape secrets/telemetry above already use.
	// Set via SetMesh, a late setter for the same reason SetLocalNodeID
	// is: cmd/levelrail's mesh setup runs after NewRouter is called.
	mesh MeshStatusProvider
	// meshPaths reports whether a remote node is reachable over the mesh,
	// set via SetMeshPaths. nil reads as "mesh networking is off".
	meshPaths meshpath.Resolver
	// agentTunnels says whether a node's agent advertises ingress tunnels; nil means none.
	agentTunnels func(nodeID string) bool
	// meshHubResolver turns a hostname advertise host into the mesh endpoint IP; nil keeps the IP-only rule.
	meshHubResolver *meshnet.HubHostResolver
	// dnsQueryLog is nil when mesh DNS query visibility is not wired; the routes then report disabled.
	dnsQueryLog *meshnet.QueryLog
	// egressLog serves the persisted dry run log; nil means the log route reports it as unavailable.
	egressLog EgressDryRunLogReader
	// egressFlush saves lookups still in memory before the egress report reads the store.
	egressFlush func(context.Context) error
	// meshDNSStatus is nil unless the bridge gateway resolver is wired; the doctor check then stays silent.
	meshDNSStatus func(ctx context.Context) meshnet.GatewayStatus
	// multiNode holds node moves, drains, labels and selectors; nil means 501.
	multiNode *multiNodeState
	// nodeFailure is nil unless WithNodeFailure was applied.
	nodeFailure *nodefailure.Controller
	// joinTokenTTL overrides nodeJoinTokenTTL, see WithNodeJoinTokenTTL.
	joinTokenTTL time.Duration
	// meshRotator is the same node's *network.Coordinator, narrowed to
	// MeshKeyRotator. nil is valid, same shape as mesh above; set
	// together with it by SetMesh.
	meshRotator MeshKeyRotator
	// autoPlacementEnabled gates autoPlaceNode (scheduling.go): simple
	// spread scheduling for a create request that omits node_id. Defaults
	// to true (NewRouter's own struct literal below); cmd/levelrail/
	// main.go reads APP_AUTO_PLACEMENT and calls WithAutoPlacement(false)
	// to disable it, the same "this package never reads the environment
	// directly" convention WithSessionTTL's own doc comment establishes.
	autoPlacementEnabled bool
	placementPolicy      placement.Policy
	decisions            PlacementDecisionStore

	// doctorHTTPClient is the http.Client method surface GET
	// /api/v1/system/doctor's network checks (public_ip,
	// external_reachability_*, acme_reachability, clock_skew) use to
	// reach the outside world. nil means "use http.DefaultClient", the
	// real default; tests inject a fake so no doctor test performs a
	// real outbound request.
	doctorHTTPClient doctorHTTPDoer
	// doctorDialContext dials a raw TCP connection for
	// external_reachability_*. nil means "use
	// (&net.Dialer{}).DialContext", the real default.
	doctorDialContext doctorDialContextFunc
	// caSwitchNotice reports a failed CA switch awaiting retry. nil means
	// ingress.CASwitchNotice; tests inject it because that state is process-wide.
	caSwitchNotice func() string
	// doctorNumCPU reports this host's CPU core count for the cpu check.
	// nil means "use runtime.NumCPU".
	doctorNumCPU func() int
	// doctorHostMemory reads this host's total/available memory for the
	// ram check. nil means "use telemetry.HostMemoryBytes".
	doctorHostMemory       func() (totalBytes, availableBytes int64, err error)
	gameStatus             gameStatusCache // per-app game status answers, see game_status.go
	doctorNetworkTimeout   time.Duration   // 0 means "use defaultDoctorNetworkTimeout", set via WithDoctorNetworkTimeout
	doctorPublicIPEndpoint string          // "" means "use defaultDoctorPublicIPEndpoint", set via WithDoctorPublicIPEndpoint
	doctorClockSkewWarnAge time.Duration   // 0 means "use defaultDoctorClockSkewWarnAge", set via WithDoctorClockSkewWarnAge
	doctorMinRAMBytes      int64           // 0 means "use defaultDoctorMinRAMBytes", set via WithDoctorMinRAMBytes
	doctorMinCPUCount      int             // 0 means "use defaultDoctorMinCPUCount", set via WithDoctorMinCPUCount
	// doctorAgentAdvertiseHost/doctorAgentAdvertisePort are the
	// APP_AGENT_ADVERTISE_HOST/APP_AGENT_ADDR-derived address agents dial
	// to reach this control plane, set via WithDoctorAgentAdvertise. Empty
	// host/zero port means agent_advertise_reachability reports unknown.
	doctorAgentAdvertiseHost string
	doctorAgentAdvertisePort int
	doctorDiskIOWarnLatency  time.Duration // 0 means "use defaultDoctorDiskIOWarnLatency", set via WithDoctorDiskIOWarnLatency

	cpBackups           ControlPlaneBackupManager // nil is valid: /system/backups routes return 501
	archives            *archive.Manager          // nil is valid: /archives routes return 501
	archiveSettings     ArchiveSettingsStore
	archiveWake         chan struct{}
	archiveWakeOnce     sync.Once
	cpBackupScheduleOff bool               // APP_CONTROL_PLANE_BACKUP_INTERVAL=0, set via WithControlPlaneBackupScheduleDisabled
	cpDR                ControlPlaneDR     // nil is valid: /system/control-plane-dr routes return 501
	rehydrateStore      rehydrate.RunStore // nil keeps whole-server recovery reports in memory
	rehydrateOnce       sync.Once
	rehydrateSvc        *rehydrate.Service
	rehydrateErr        error

	authEngine   *authengine.Engine // set by WithAuthEngine, or built by NewRouter when absent
	libSessions  *authengine.Sessions
	mfaLib       *authLibMFA
	authLibOAuth AuthLibOAuth

	accountSelf  accountSelfState
	gravatar     gravatarResolver
	imageImport  imageImporter
	cpDRMaterial EscrowMaterialReader
	authLib      authLibState // the library engine behind token and device routes

	shutdown shutdownState

	branchDeploys  BranchDeployStore // always set
	contextConfigs ContextConfigStore
	buildSettings  BuildSettingsStore
	branchDeployMu sync.Mutex

	// dns01ProviderCheck nil means no provider, so enabling dns01 is refused.
	dns01ProviderCheck func(context.Context) bool
	// dns01HostCheck nil means a connected provider covers every host.
	dns01HostCheck func(ctx context.Context, host string) bool

	// dnsCredCache holds the last scheduled DNS credential access check.
	dnsCredCache dnsCredentialCache
	// secretRefCache holds the last scheduled secret reference check.
	secretRefCache secretRefHealthCache

	tunnelRoutes cloudflaretunnel.RouteReader

	// Seams and cache of the git source health and repoint routes; nil funcs use the real calls.
	listRemoteRefs listRemoteRefsFunc
	lookupRepo     func(context.Context, gitprovider.RepoTarget) (gitprovider.RepoInfo, error)
	commitExists   func(context.Context, gitprovider.RepoTarget, string) (bool, error)
	gitHealth      gitHealthCache
}

// NewRouter builds a Router. logger defaults to slog.Default() if nil.
func NewRouter(logger *slog.Logger, b *brand.Brand, s Store, opts ...Option) *Router {
	// build: d81d54f3e493
	if logger == nil {
		logger = slog.Default()
	}
	rt := &Router{
		predeploySnapshots:          predeployStoreOf(s),
		projectRestorePoints:        projectRestorePointStoreOf(s),
		cloudflareInventory:         cloudflareInventoryStoreOf(s),
		nodeWake:                    nodeWakeStoreOf(s),
		cloudConnRows:               cloudConnStoreOf(s),
		trackingRows:                trackingStoreOf(s),
		k8sClusterRows:              k8sClusterStoreOf(s),
		k8sDeploymentRows:           k8sDeploymentStoreOf(s),
		logger:                      logger,
		cancels:                     deploy.NewCancelRegistry(),
		startingDeploys:             map[string]int{},
		brand:                       b,
		apps:                        s,
		appGroups:                   s,
		appCompose:                  s,
		customTemplates:             s,
		templateCompat:              s,
		templateSources:             s,
		deploys:                     s,
		deployAttempts:              s,
		probeAttempts:               s,
		databases:                   s,
		auth:                        &memoAuthStore{AuthStore: s},
		tokens:                      s,
		nodes:                       s,
		projects:                    s,
		organizations:               s,
		environments:                s,
		certs:                       s,
		staticSites:                 s,
		ingressSettings:             s,
		domains:                     s,
		domainBasicAuth:             s,
		domainMaintenance:           s,
		hookRuns:                    s,
		deployApprovals:             s,
		domainTLSCert:               s,
		domainWAF:                   s,
		domainClientCerts:           s,
		domainAuthGate:              s,
		appKeys:                     s,
		appKeyMeter:                 appkeys.NewMeter(),
		domainRedirect:              s,
		domainErrorPages:            s,
		domainWellKnown:             s,
		domainSearchVisibility:      s,
		domainLimits:                s,
		domainTuning:                s,
		domainACME:                  s,
		domainReach:                 s,
		domainPolicy:                domainPolicyDeps{store: s},
		cachePurges:                 s,
		edgeFW:                      edgeFirewallDeps{store: s, engine: edgefw.Default()},
		lookupHost:                  defaultLookupHost,
		domainChecks:                newDomainCheckCache(),
		traffic:                     newTrafficState(),
		backupTargets:               s,
		registryCredentials:         s,
		networkShares:               s,
		nasSNMP:                     s,
		networkDevices:              s,
		deviceSNMP:                  s,
		externalApps:                s,
		firewallRules:               s,
		appStreams:                  s,
		firewallRequiredPorts:       firewall.DefaultRequiredPorts,
		hostFirewallRun:             execFirewallCommand,
		hostFirewallLookPath:        exec.LookPath,
		hostFirewallSSHPorts:        hostFirewallSSHPorts(),
		backupHistory:               s,
		backupVerifications:         s,
		restoreHistory:              s,
		baseBackupHistory:           s,
		pitrRestoreHistory:          s,
		majorUpgrades:               s,
		serviceVolumeBackupHistory:  s,
		serviceVolumeBackupSchedule: s,
		serviceVolumeRestoreHistory: s,
		gitSources:                  s,
		appSchedules:                s,
		scheduledDeploys:            s,
		prCommentCommands:           s,
		githubActions:               s,
		ciTrusts:                    s,
		imageAutoUpdates:            s,
		buildHooks:                  s,
		forms:                       formsStoreOf(s),
		formsRT:                     &formsRuntime{},
		appSleep:                    s,
		dataImports:                 s,
		migrationHub:                s,
		migrationVerify:             s,
		verifyLive:                  &verifyLive{},
		migrationChecklists:         s,
		appImports:                  s,
		appImportLive:               newAppImportState(),
		hubState:                    newHubState(),
		advisor:                     newAdvisorCache(),
		externalDatabases:           s,
		canaries:                    s,
		candidates:                  s,
		dbQueries:                   s,
		dbAuditStore:                s,
		resolveBranchSHA:            resolveRemoteBranchSHA,
		gitCommits:                  newGitCommitsCache(),
		previewEnvironments:         s,
		branchDeploys:               s,
		githubApp:                   s,
		security:                    s,
		sec:                         newSecurityState(),
		githubAppClient:             githubapp.NewClient(),
		githubUser:                  githubapp.NewClient(),
		githubAppState:              newPendingState(),
		githubAppManifestConfig:     githubapp.DefaultManifestConfig(),
		gitConns:                    s,
		gitConnState:                newPendingState(),
		gitlabAppClient:             gitlabapp.NewClient(),
		listBranches:                listRemoteBranches,
		detect:                      build.Detect,
		importFiles:                 func() importplan.FileSource { return importplan.NewHTTPFiles() },
		mfaPending:                  newMFAPendingStore(),
		passkeyLogin:                newLoginLimiter(),
		setupTokenGuess:             newLoginLimiter(),
		wakeTokenGuess:              newLoginLimiter(),
		devicePollLimit:             newAPIRateLimiter(devicePollPerMinute),
		dbRevealLimit:               newDBRevealLimiter(),
		emailRevealLimit:            newEmailRevealLimiter(),
		mfaVerify:                   newLoginLimiter(),
		pushSubscriptions:           s,
		oauthSettings:               s,
		oauthIdentities:             s,
		oauthState:                  newOAuthStateStore(),
		oauthClientFactory:          defaultOAuthClientFactory,
		emailSettings:               s,
		emailProviders:              s,
		trafficExport:               s,
		observability:               s,
		cloudflareTunnel:            s,
		tailscale:                   s,
		cloudflareDNS:               s,
		route53DNS:                  s,
		googleCloudDNS:              s,
		dnsTokenStore:               s,
		nodeProvisions:              s,
		nodeProviderConns:           s,
		packageRegistries:           s,
		sshProvisions:               s,
		nodeProviderCatalog:         newProviderCatalogCache(),
		registry:                    s,
		vault:                       s,
		registryCatalog:             registrycatalog.NewClient(),
		registryCatalogExternal:     registrycatalog.NewExternalClient(),
		dockerHubClient:             dockerhub.NewClient(),
		sessionLinkTokens:           s,
		forgotPasswordByIP:          newLoginLimiter(),
		forgotPasswordByEmail:       newLoginLimiter(),
		deviceFlow:                  newAPIRateLimiter(deviceStartRatePerMinute()),
		instance:                    s,
		instanceLimit:               newAPIRateLimiter(instanceInfoRatePerMinute()),
		instanceMemo:                &instanceCache{},
		loginCodes:                  s,
		codeLogin:                   newCodeLoginState(),
		fetchLatestRelease:          defaultFetchLatestRelease,
		updatesCache:                newUpdatesCache(),
		updateSettings:              s,
		deployURLSettings:           deployURLSettingsOf(s),
		brandSettings:               brandSettingsOf(s),
		accountSSHKeys:              accountSSHKeysOf(s),
		bootstrapScripts:            bootstrapScriptStoreOf(s),
		upgradeFetchers:             upgrade.DefaultFetchers(b.RepoSlug()),
		channelUpdatesCache:         upgrade.NewCache(),
		releaseHist:                 newReleaseHistorySource(b.RepoSlug()),
		auditLog:                    s,
		scheduledTasks:              s,
		featureFlags:                s,
		tags:                        s,
		appIntegrations:             s,
		bitbucketAppClient:          bitbucketapp.NewClient(),
		giteaAppClient:              giteaapp.NewClient(),
		bitbucketServerClient:       bitbucketserver.NewClient(),
		azureDevOpsClient:           azuredevops.NewClient(),
		onboarding:                  s,
		webhookDeliveries:           s,
		cloneRestoreHistory:         s,
		volumeCloneRestoreHistory:   s,
		appVolumeMoves:              s,
		policies:                    s,
		invites:                     s,
		roles:                       &memoRolesStore{RoleStore: s},
		aiChat:                      s,
		aiControl:                   s,
		agents:                      s,
		autoPlacementEnabled:        true,
		placementPolicy:             placement.DefaultPolicy(),
	}
	// Bound method values, so they must be assigned after rt exists
	// rather than in the struct literal above; same reasoning as
	// rt.sessions below. Both are overridable directly by this
	// package's own tests, no Option needed.
	rt.dnsRecordManager = rt.resolveDNSRecordManager
	rt.fetchLatestRelease = func(ctx context.Context) (*githubRelease, error) {
		return fetchLatestReleaseVia(ctx, rt.fallbackMirrorEntries(ctx)...)
	}
	rt.fetch = rt.gitCheckout
	rt.gitSourceFetch = rt.gitCheckoutWithToken
	if c, ok := any(s).(ComposeDBBackupStore); ok {
		rt.composeDBBackups = c
	}
	if g, ok := any(s).(GitPushStore); ok {
		rt.gitPushStore = g
	}
	if g, ok := any(s).(SetupGuideStore); ok {
		rt.setupGuide = g
	}
	if g, ok := any(s).(GateStore); ok {
		rt.gate = g
	}
	if e, ok := any(s).(DeployExitStore); ok {
		rt.deployExits = e
	}
	if t, ok := any(s).(DeployLogTemplateStore); ok {
		rt.deployLogTemplates = t
	}
	if k, ok := any(s).(TrialKeeper); ok {
		rt.trialKeeper = k
	}
	rt.dnsRecordStatus = defaultDNSRecordStatus

	rt.dash = newDashboardCache(0, 0)
	rt.dashboards, _ = s.(DashboardStore)
	rt.chaosResults, _ = s.(ChaosStore)
	rt.benchmarks, _ = s.(BenchmarkStore)
	rt.emailDeliveries, _ = s.(EmailDeliveryStore)
	rt.splitStore, _ = s.(SplitTestStore)
	rt.templateUpgrades.bind(rt, s)
	for _, opt := range opts {
		opt(rt)
	}
	// Counts failed warning source reads, see attention_sampler.go.
	rt.logger = slog.New(attentionFailureHandler{rt.logger.Handler(), &rt.attentionReadFailures})
	if rt.sourceCache == nil {
		rt.sourceCache = sourcecache.New(sourcecache.ConfigFromEnv(""), logger)
	}
	if e, ok := any(s).(build.AppCacheEpochs); ok {
		build.SetAppCacheEpochs(e)
	}
	rt.attachRuntimeSettings(s)
	rt.attachLiveLimits()
	rt.attachRepoCache(s)
	rt.attachGitConnStore(s)
	rt.attachGitReliability(s)
	rt.warmDashboardCaches()
	// sessions is built after options are applied, not in the struct
	// literal above, specifically so WithSessionTTL can influence it:
	// sessionStore reads its TTL once at construction, it isn't a field
	// re-read on every create() call.
	rt.sessions = newSessionStore(rt.sessionTTL)
	if rt.sessionTTL > 0 && rt.runtimeSettings != nil {
		// WithSessionTTL seeds the default only; a saved sessions.max_lifetime wins.
		_ = rt.runtimeSettings.SetDefault(runtimesettings.KeySessionsMaxLifetime,
			min(max(rt.sessionTTL, runtimesettings.SessionLifetimeFloor), runtimesettings.SessionLimitCeiling).String())
	}
	rt.sessions.liveTTL = rt.pinnedLifetime
	if ps, ok := any(s).(PinnedSessionStore); ok {
		rt.sessions.db = ps
	}
	if ls, ok := any(s).(LoginLinkStore); ok {
		rt.loginLinks = ls
		rt.sessions.onRevokeAll = func(userID string) {
			rt.revokeLoginLinks(context.Background(), userID)
			rt.revokeCalendarFeed(context.Background(), userID)
		}
	}
	rt.attachAuthEngine(s)
	rt.attachSSO(s)
	rt.attachEnvProtection(s)
	rt.cliConsole = newCLIConsoleState()
	rt.mobile = newMobileState()
	rt.cliPair = newCLIPairState()
	rt.peerPair = newAPIRateLimiter(envInt(envPeerPairPerMinute, 10))
	rt.peerUploads = peerbackup.NewTracker()
	if is, ok := s.(IdempotencyStore); ok {
		rt.idempotency = is
	}
	rt.attachMail(s)
	rt.attachCertLedger(s)
	if cs, ok := s.(ContextConfigStore); ok {
		rt.contextConfigs = cs
	}
	if bs, ok := s.(BuildSettingsStore); ok {
		rt.buildSettings = bs
	}
	// Set here, not in Handler: requests read these while another Handler call builds.
	rt.devLoginToken, _ = rt.devLoginEnabled()
	rt.slowRequests.stats.bound = rt.liveRouteStatBound
	rt.slowRequests.flight.config, rt.slowRequests.flight.logger = rt.liveFlightConfig, rt.logger
	rt.watchRollouts()
	return rt
}
