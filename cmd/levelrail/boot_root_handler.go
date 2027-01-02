package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/ai"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/archive"
	"github.com/glincker/levelrail/internal/awshub"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploylog"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/failsummary"
	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/gpu"
	"github.com/glincker/levelrail/internal/hetznerhub"
	"github.com/glincker/levelrail/internal/hostactions"
	"github.com/glincker/levelrail/internal/hostdiag"
	"github.com/glincker/levelrail/internal/imageupdate"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/nodefailure"
	"github.com/glincker/levelrail/internal/providerstatus"
	"github.com/glincker/levelrail/internal/reconcile"
	registryreconcile "github.com/glincker/levelrail/internal/reconcile/registry"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sandbox"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/web"
)

// rootDeps carries everything rootHandler wires into the API router.
type rootDeps struct {
	ctx                 context.Context // process lifetime; nil means background
	logger              *slog.Logger
	b                   *brand.Brand
	db                  *store.DB
	telemetryDB         *telemetry.DB
	alertingDB          *alerting.DB
	secretsManager      *secrets.Manager
	cloudflareHub       *cloudflarehub.Service
	masterKeyFilePath   string
	webhookHandler      http.Handler
	client              *docker.Client
	builder             *deploy.Pipeline
	buildClient         *build.Client
	deployRecorder      *deploylog.Recorder
	logBroadcaster      *telemetry.LogBroadcaster
	deployDispatcher    *alerting.DeployDispatcher
	actionLinks         *alerting.ActionLinks
	failureSummaries    *failsummary.Service
	backupRunner        *backup.Runner
	backupVerifyRunner  *backup.VerifyRunner
	agentRegistry       *agent.Registry
	agentCAFingerprint  string
	agentCANotAfter     time.Time
	emailSender         email.Sender
	scheduledTaskRunner *scheduledtask.Runner
	functionQueue       *functions.Queue
	engine              *reconcile.Engine
	ingressDriver       *ingressdriver.Driver
	pushVAPIDPublicKey  string
	pendingStages       func() []string
}

// rootHandler mounts the API under /api/ and the embedded frontend everywhere else, on one server.
// Optional dependencies (secrets, webhook, builder) are applied only when non-nil, to avoid nil-interface panics.
func rootHandler(d rootDeps) (http.Handler, *api.Router) {
	logger := d.logger
	b := d.b
	db := d.db
	telemetryDB := d.telemetryDB
	alertingDB := d.alertingDB
	secretsManager := d.secretsManager
	masterKeyFilePath := d.masterKeyFilePath
	webhookHandler := d.webhookHandler
	client := d.client
	builder := d.builder
	deployRecorder := d.deployRecorder
	logBroadcaster := d.logBroadcaster
	deployDispatcher := d.deployDispatcher
	backupRunner := d.backupRunner
	backupVerifyRunner := d.backupVerifyRunner
	agentRegistry := d.agentRegistry
	agentCAFingerprint := d.agentCAFingerprint
	emailSender := d.emailSender
	scheduledTaskRunner := d.scheduledTaskRunner
	fq := d.functionQueue
	if fq == nil {
		fq = &functions.Queue{Config: functions.TriggerConfigFromEnv(os.LookupEnv)}
	}
	engine := d.engine
	ingressDriver := d.ingressDriver
	pushVAPIDPublicKey := d.pushVAPIDPublicKey
	dataDir := os.Getenv("APP_DATA_DIR")
	if dataDir == "" {
		dataDir = defaultDataDir
	}
	trustRoot := selfupgrade.NewTrustRoot(selfupgrade.TUFCacheDir(dataDir), logger)
	opts := []api.Option{
		api.WithReconcileNudger(engine),
		api.WithStaticRootDir(filepath.Join(dataDir, "static")),
		api.WithDeployGate(db, deployGateDefaults()),
		api.WithReadinessProbes(api.ReadinessProbes{Database: db.PingContext, Migrations: db.MigrationsCurrent, EngineStarted: engine.Started}),
		api.WithPendingStages(d.pendingStages),
		api.WithTelemetryQuerier(telemetry.NewLocalFederator(telemetryDB)),
		api.WithTraceStore(telemetryDB),
		api.WithErrorStore(telemetryDB),
		api.WithLogPipelineStore(telemetryDB),
		api.WithLogBudgetStore(telemetryDB),
		api.WithTelemetryStorageStore(telemetryDB),
		api.WithAccessSource(api.EdgeAccess{Stats: ingressdriver.DefaultRequestStats(), Log: ingressdriver.DefaultAccessLog()}),
		api.WithRequestSummaryWindow(requestSummaryWindow()),
		api.WithAlertRules(alertingDB),
		api.WithActionLinks(d.actionLinks),
		api.WithAlertNoise(alertingDB),
		api.WithAlertDefaults(alertingDB),
		api.WithInbox(alertingDB),
		api.WithStatusPage(db, statusPageConfig(logger), statusPageRateLimit(logger)),
		api.WithDeployNotifyTargets(alertingDB),
		api.WithDeployNotifier(deployDispatcher),
		api.WithNotificationChannels(alertingDB),
		upgradeSchedulingOption(db, deployDispatcher),
		api.WithNotificationChannelTester(deployDispatcher),
		api.WithNotificationDeliveries(alertingDB),
		api.WithApprovalChatNotifier(deployDispatcher),
		api.WithDeviceLoginNotifier(deployDispatcher),
		api.WithDashboardURL(dashboardBaseURL()),
		api.WithFirewallRequiredPorts(platformRequiredPorts()),
		api.WithExposure(newExposureManager(b.RuleCommentPrefix()), db),
		api.WithDatabaseAccess(db, dbaccess.TTLLimitsFromEnv(os.Getenv)),
		api.WithDatabasePasswordRotation(db),
		api.WithSessionTTL(sessionTTL(logger)),
		api.WithRequestLogThresholds(slowRequestThreshold(logger), criticalRequestThreshold(logger)),
		api.WithDashboardCache(envDurationOr(logger, "APP_DASHBOARD_CACHE_TTL", 5*time.Second), envDurationOr(logger, "APP_DASHBOARD_CACHE_STALE", time.Minute)),
		api.WithAutoPlacement(autoPlacementEnabled(logger)),
		api.WithPlacementPolicy(placementPolicyFromEnv(logger)),
		api.WithHSTS(hstsEnabled(logger)),
		api.WithAllowInsecureLogin(allowInsecureLogin(logger)),
		api.WithNewDeviceApproval(api.NewDeviceApprovalFromEnv()),
		api.WithAPIRateLimit(apiRateLimitReadRPM(logger), apiRateLimitWriteRPM(logger)),
		api.WithWebhookRateLimit(webhookRateLimitRPM(logger)),
		api.WithWebhookIPRateLimit(webhookIPRateLimitRPM(logger)),
		api.WithTokenRedeemRateLimit(runtimesettings.ClampLimit(runtimesettings.KeyAPIRateLimitRedeem, apiRateLimitRPM(logger, "APP_API_RATE_LIMIT_TOKEN_REDEEM_RPM", defaultTokenRedeemRateLimitRPM))),
		api.WithDataDir(dataDir),
		api.WithTrustRoot(trustRoot),
		api.WithReleaseSchemaSource(api.NewReleaseSchemaFetcher(dataDir, trustRoot)),
		api.WithSourceCache(sourcecache.New(sourcecache.ConfigFromEnv(filepath.Join(dataDir, "source-cache")), logger)),
		api.WithControlPlaneBackups(cpbackup.NewManager(db, dataDir)),
		api.WithArchives(archive.New(db.DB, dataDir), db),
		multiNodeOption(db),
		api.WithNodeFailure(db, nodefailure.ConfigFromEnv(os.LookupEnv)),
		api.WithNodeJoinTokenTTL(nodeJoinTokenTTL(logger)),
		api.WithDockerPinger(client),
		api.WithImageLister(client),
		api.WithContainerLister(client),
		api.WithDockerDiskUsager(client),
		api.WithDockerPruner(client),
		api.WithAppBrokers(db),
		api.WithOrphanedVolumeManager(client),
		api.WithOrphanedContainerManager(client),
		api.WithRegistryAuthTester(client),
		api.WithDBPinger(db),
		api.WithAgentCAFingerprint(agentCAFingerprint),
		api.WithAgentCANotAfter(d.agentCANotAfter),
		api.WithSecretRotationWarnAge(secretRotationWarnAge(logger)),
		api.WithDoctorDiskWarningBytes(doctorDiskWarningBytes(logger)),
		api.WithIngressPortOwner(ingressDriver),
		api.WithDoctorIngressPorts(ingressPortFromAddr(ingressHTTPAddr()), ingressPortFromAddr(ingressHTTPSAddr())),
		api.WithIngressBoundPorts(ingressDriver.BoundPorts),
		api.WithIngressListenAddr(ingressHTTPSAddr()),
		api.WithCertCacheReset(ingressDriver.ResetCertCache),
		api.WithDashboardListenAddr(httpAddr()),
		api.WithDoctorNetworkTimeout(doctorNetworkTimeout(logger)),
		api.WithDoctorPublicIPEndpoint(os.Getenv("APP_DOCTOR_PUBLIC_IP_ENDPOINT")),
		api.WithDoctorClockSkewWarnAge(doctorClockSkewWarnAge(logger)),
		api.WithDoctorMinRAMBytes(doctorMinRAMBytes(logger)),
		api.WithDoctorMinCPUCount(doctorMinCPUCount(logger)),
		api.WithDoctorAgentAdvertise(agentAdvertiseHost(), ingressPortFromAddr(agentAddr())),
		api.WithDoctorDiskIOWarnLatency(doctorDiskIOWarnLatency(logger)),
		replicaPromoteOption(db, client, agentRegistry),
		api.WithExecRuntime(func(nodeID string) (docker.Runtime, error) {
			return execNodeTransport(client, agentRegistry, nodeID)
		}),
		imageInventoryOption(func(nodeID string) (docker.Runtime, error) {
			return resolveNodeTransport(client, agentRegistry, nodeID)
		}),
		buildCacheOption(func(nodeID string) (docker.Runtime, error) {
			return resolveNodeTransport(client, agentRegistry, nodeID)
		}),
		imageVerifyOption(logger),
		imageSignatureAPIOption(signatureCtx(d.ctx), db, logger, secretsManager),
		// Applied unconditionally: scheduledTaskRunner is always non-nil.
		api.WithScheduledTaskRunner(scheduledTaskRunner),
		api.WithJobLimits(jobsPerAppCap(scheduledTaskRunner)),
		api.WithFunctionTriggers(db, fq.Config, fq.Kick),
		api.WithFunctionQueue(d.functionQueue),
		api.WithCertExpiryWarningWindow(certExpiryWarningWindow(logger)),
		api.WithCertRenewalTracking(alertingDB, certRenewalStalledThreshold(logger)),
		api.WithNodeAlertThresholds(
			patchStatusThreshold(logger), nodeDiskSpaceThreshold(logger),
			nodeCPUThreshold(logger), nodeMemoryThreshold(logger),
		),
		api.WithResourceRecommendationLookback(resourceRecommendationLookback(logger)),
		api.WithAnalysisReports(db),
		api.WithCapacityForecastLookback(capacityForecastLookback(logger)),
		api.WithPreviewTTL(previewTTL(logger)),
		api.WithPreviewLimits(previewLimits(logger)),
		api.WithPRCommentCommands(prCommentCommandConfig(logger)),
		api.WithPreviewStuckAfter(previewStuckAfter(logger)),
		api.WithStaticOrphanGrace(staticOrphanGrace(logger)),
		api.WithInviteTTL(inviteTTL(logger)),
		api.WithWebhookFailedDeliveryLimits(
			positiveIntEnv(logger, "APP_WEBHOOK_FAILED_DELIVERY_KEEP"),
			positiveIntEnv(logger, "APP_WEBHOOK_FAILED_BODY_BYTES"),
		),
		api.WithDeployApprovalTTL(deployApprovalTTL(logger)),
		api.WithPublicHost(publicHost()),
		api.WithPublicHostSource(publicHostSource()),
		api.WithStandaloneSafety(standaloneSafety()),
		api.WithHTTPSEnableLimits(0, acmePendingTimeout(logger)),
		api.WithACMEDefaultDirectory(acmeDefaultDirectory()),
		api.WithDeployLogQuerier(telemetryDB),
		api.WithDeployRecorder(deployRecorder),
		api.WithDeploySafety(db, client),
		api.WithImageCheck(imageupdate.HTTPTagLister{}),
		api.WithPublishLocks(db),
		api.WithDeployMaxConcurrent(deployMaxConcurrent(logger)),
		api.WithWakeToken(appWakeToken()),
		api.WithLogBroadcaster(logBroadcaster),
		// emailSender is always non-nil (run() builds it unconditionally):
		// forgot-password always exists, it just fails clearly at send
		// time when nothing is actually configured.
		api.WithEmailSender(emailSender),
		// Applied unconditionally, like WithEmailSender; the 501 covers the no-key case.
		api.WithPushVAPIDPublicKey(pushVAPIDPublicKey),
	}
	authOpts, err := authEngineOptions(context.Background(), logger, b, db.DB, secretsManager)
	if err != nil {
		logger.Error("auth engine setup failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	opts = append(opts, authOpts...)
	if secretsManager != nil {
		opts = append(opts, api.WithSecretSetter(secretsManager))
		opts = append(opts, api.WithMasterKeyRotation(secretsManager, masterKeyFilePath))
		if w, werr := keyWrapperFromEnv(os.Getenv); werr == nil && w != nil {
			opts = append(opts, api.WithMasterKeyWrapper(w))
		}
		opts = append(opts, api.WithSecretBinding(secretsManager))
		opts = append(opts, api.WithDoctorMasterKeyRotationWarnAge(doctorMasterKeyRotationWarnAge(logger)))
		// Gated on the master key: every secret write path requires one, so the count is meaningless without it.
		opts = append(opts, api.WithStaleSecretCounter(db))
		// Email settings' SMTP password / SES secret access key go
		// through the same secretsManager as everything else here.
		opts = append(opts, api.WithEmailSecrets(secretsManager))
		// Traffic export sink credentials use the same secretsManager; the service taps the ingress access log.
		if svc := startTrafficExport(context.Background(), logger, b, db, secretsManager); svc != nil {
			opts = append(opts, api.WithTrafficExport(secretsManager, svc))
		}
		// Cloudflare Tunnel's token goes through the same secretsManager,
		// same nil-interface hazard as everything else in this block.
		opts = append(opts, api.WithCloudflareTunnelSecrets(secretsManager))
		opts = append(opts, api.WithTailscaleSecrets(secretsManager))
		// Cloudflare DNS-01's API token (a distinct credential from the
		// Tunnel connector token above) goes through the same
		// secretsManager, same nil-interface hazard.
		opts = append(opts, api.WithCloudflareDNSSecrets(secretsManager))
		if d.cloudflareHub != nil {
			opts = append(opts, api.WithCloudflareHub(d.cloudflareHub))
		}
		opts = append(opts, api.WithHetznerHub(hetznerhub.New(secretsManager)))
		opts = append(opts, api.WithSandboxHub(sandbox.NewService(api.SandboxHubStore(db), secretsManager, "")))
		opts = append(opts, api.WithAWSHub(awshub.New(secretsManager, cloudconn.NewAWSProvider(cloudconn.AWSOptions{}))))
		opts = append(opts, api.WithDigitalOceanHub(dohub.New(secretsManager, secrets.ErrValueNotFound)))
		// Route53 DNS-01's access key pair (a second, independent ACME
		// DNS-01 provider from Cloudflare DNS-01 above) goes through the
		// same secretsManager, same nil-interface hazard.
		opts = append(opts, api.WithRoute53DNSSecrets(secretsManager))
		// DNS records management reads back the same two credentials
		// above (it needs the plaintext value, not just presence), still
		// through secretsManager.
		opts = append(opts, api.WithCloudflareDNSTokenResolver(secretsManager))
		opts = append(opts, api.WithRoute53DNSCredentialResolver(secretsManager))
		opts = append(opts, api.WithGoogleCloudDNSSecrets(secretsManager), api.WithDNSTokenSecrets(secretsManager))
		// A cloud node provider's API token (Hetzner, DigitalOcean) goes
		// through the same secretsManager, same nil-interface hazard.
		opts = append(opts, api.WithNodeProviderSecrets(secretsManager))
		// The built-in registry's generated password goes through the
		// same secretsManager, same nil-interface hazard.
		opts = append(opts, api.WithRegistrySecrets(secretsManager))
		if rtx := sharedRegistryTransfer(); rtx != nil {
			opts = append(opts, api.WithRegistryTokenService(rtx.tokens), api.WithRegistryTokenActive(registryreconcile.TokenAuthActive))
		}
		// The built-in registry catalog picker resolves the same
		// generated password server-side to authenticate its own upstream
		// query, same nil-interface hazard.
		opts = append(opts, api.WithRegistryCatalogSecrets(secretsManager))
		// The external Vault integration's own token/AppRole secret ID
		// goes through the same secretsManager, same nil-interface hazard.
		opts = append(opts, api.WithVaultSecrets(secretsManager))
		// Per-domain HTTP Basic Auth passwords go through the same
		// secretsManager, same nil-interface hazard.
		opts = append(opts, api.WithDomainBasicAuthSecrets(secretsManager))
		// BYO TLS certificate uploads go through the same secretsManager,
		// same nil-interface hazard.
		opts = append(opts, api.WithDomainTLSCertSecrets(secretsManager))
		// Same master-key gate as the other secret-backed options.
		opts = append(opts, api.WithGitSourceSecrets(secretsManager))
		// Compose ingestion's generated template secrets (SERVICE_PASSWORD_*
		// etc, internal/compose.ResolveMagicVars): same secretsManager,
		// same nil-interface hazard as everything else in this block.
		opts = append(opts, api.WithComposeSecrets(secretsManager))
		// OAuth provider client secrets (Google/GitHub sign-in): same
		// secretsManager, same nil-interface hazard as everything else in
		// this block.
		opts = append(opts, api.WithOAuthSecrets(secretsManager))
		// Skipped without a master key: backup targets store and read credentials through secretsManager.
		creds := backupCreds(db, secretsManager)
		probeSettings := runtimesettings.New(db, nil)
		dbRT := databaseRuntime(d.db, client, agentRegistry)
		restoreRunner := &backup.RestoreRunner{
			Store:            db,
			Secrets:          creds,
			Downloader:       routedStorage(agentRegistry),
			Restorer:         &backup.ContainerRestorer{Runtime: dbRT, Fences: d.db},
			VolumeRestorer:   &backup.ContainerVolumeRestorer{Runtime: client},
			Nodes:            appVolumeNodes(db, client, agentRegistry),
			Identities:       backupIdentities(backupRunner),
			Cancels:          runCancels(backupRunner),
			Prober:           &backup.ContainerProber{Runtime: dbRT},
			VolumeMountpoint: client.VolumeMountpointIfExists,
			VolumeReportMaxFiles: func(ctx context.Context) int {
				return probeSettings.Int(ctx, runtimesettings.KeyBackupVolumeReportMaxFiles)
			},
			ProbeTimeout: func(ctx context.Context) time.Duration {
				return time.Duration(probeSettings.Int(ctx, runtimesettings.KeyBackupRestoreProbeTimeoutSeconds)) * time.Second
			},
		}
		// pitrRunner's Nudge is the engine, so a PITR wipe's suspend and unsuspend are picked up immediately.
		baseBackupRunner := newBaseBackupRunner(db, creds, dbRT, backupRunner, logger)
		pitrRunner := &backup.PITRRunner{
			Store:      db,
			Secrets:    creds,
			Downloader: routedStorage(agentRegistry),
			Restorer:   &backup.ContainerPITRRestorer{Runtime: dbRT},
			WAL:        &backup.WALFetcher{Runtime: dbRT, Lister: backup.S3Lister{}, Downloader: backup.S3Downloader{}},
			WALVolume:  databaseWALArchiveVolume,
			Runtime:    dbRT,
			Nudge:      engine.Nudge,
		}
		bootCtx := d.ctx
		if bootCtx == nil {
			bootCtx = context.Background()
		}
		pitrRunner.RecoverInterruptedClones(bootCtx, logger, func(name string) string { return "db-" + name })
		pitrRunner.RecoverHeldRestores(bootCtx, logger, func(name string) string { return "db-" + name })
		prot := newBackupProtection(db, creds, client, routedStorage(agentRegistry), backupRunner, logger)
		opts = append(opts,
			api.WithBackupSecrets(secretsManager),
			// Registry credentials (build.type: image's optional
			// registryCredential field): same secretsManager, same
			// nil-interface hazard as everything else in this block.
			api.WithRegistryCredentialSecrets(secretsManager),
			api.WithRegistryRefresher(newRegistryRefresher(db, secretsManager, logger)),
			// Network shares (CIFS password only; NFS shares write no
			// secret): same secretsManager, same nil-interface hazard.
			api.WithNetworkShareSecrets(secretsManager),
			api.WithBackupRunner(backupRunner),
			mailBackupOption(backupRunner, secretsManager),
			// Volume backups reuse the database runner: one implementation serves both resource kinds.
			api.WithServiceVolumeBackupRunner(backupRunner),
			composeBackupOption(db, client, agentRegistry, backupRunner, restoreRunner),
			externalDBBackupOption(bootCtx, db, client, agentRegistry, backupRunner, secretsManager, backupIdentities(backupRunner), logger),
			deviceConfigOption(bootCtx, db, secretsManager, logger),
			hostConfigOption(bootCtx, db, secretsManager, logger),
			transferOption(bootCtx, db, d.telemetryDB, logger),
			threatOption(db, client),
			gpuMetricsOption(client),
			outageOption(db),
			api.WithLogPatterns(db),
			api.WithWallboard(db),
			api.WithProviderStatus(db, &providerstatus.Checker{}),
			syslogOption(bootCtx, db, d.telemetryDB, logger),
			serverAccountsOption(bootCtx, db, logger),
			// Needs ExecWithInput on the local runtime, the same way ContainerDumper needs Exec.
			api.WithRestoreRunner(restoreRunner),
			api.WithRunCanceler(runCancels(backupRunner)),
			api.WithServiceVolumeRestoreRunner(restoreRunner),
			api.WithRehydrateStore(db),
			// Waits for the new database to come up, unlike the restore it sits beside.
			api.WithCloneRestoreRunner(&backup.CloneRestoreRunner{
				Store:      db,
				Secrets:    creds,
				Downloader: routedStorage(agentRegistry),
				Restorer:   &backup.ContainerRestorer{Runtime: dbRT, Fences: d.db},
				Identities: backupIdentities(backupRunner),
			}),
			api.WithBranchBackends(&backup.BranchDumper{Runtime: dbRT}, &backup.ContainerRestorer{Runtime: dbRT, Fences: d.db}),
			api.WithDatabaseMasker(dbmask.Container{Runtime: dbRT}),
			// Creates the volume synchronously: a bare volume has no reconciler to wait on.
			api.WithVolumeCloneRestoreRunner(&backup.VolumeCloneRestoreRunner{
				Store:          db,
				Secrets:        creds,
				Downloader:     routedStorage(agentRegistry),
				VolumeRestorer: &backup.ContainerVolumeRestorer{Runtime: client},
				Nodes:          appVolumeNodes(db, client, agentRegistry),
				Volumes:        client,
				Identities:     backupIdentities(backupRunner),
			}),
			api.WithBackupProtection(prot, db),
			api.WithUpgradeRehearser(newUpgradeRehearsals(db, prot, logger)),
			// Streams the object straight back rather than into a container's stdin.
			api.WithBackupDownloader(&backup.DownloadRunner{
				Store:      db,
				Secrets:    creds,
				Downloader: routedStorage(agentRegistry),
			}),
			// Shares the retention scheduler's deleter, so manual and automatic deletes clean up the same way.
			api.WithBackupDeleter(&backup.DeleteRunner{
				Store:      db,
				Secrets:    creds,
				Deleter:    routedStorage(agentRegistry),
				Tombstones: db,
				Logger:     logger,
			}),
			// Re-downloads and re-checks a succeeded backup's own stored
			// object for corruption, never attempting a live restore: the
			// same instance scheduler.Verifier below uses automatically.
			api.WithBackupVerifier(backupVerifyRunner),
			// Probes a target's bucket over its stored credentials with a
			// cheap HeadBucket call: same secretsManager dependency, same
			// nil-interface hazard as everything else in this block.
			api.WithBackupTargetTester(&backup.TargetTester{
				Store:   db,
				Secrets: creds,
				Tester:  routedStorage(agentRegistry),
			}),
			// Reads and writes through secretsManager directly, so no separate runner type is needed.
			api.WithGitHubAppSecrets(secretsManager),
			// GitLab, Bitbucket and Gitea connections share the secrets manager, same
			// nil-interface hazard as the GitHub App connection just above.
			api.WithGitConnectionSecrets(secretsManager),
			api.WithAIVault(ai.NewVault(db, secretsManager, logger)),
			api.WithAIUsage(db),
			api.WithDatabaseAsk(setupDatabaseAsk(db, secretsManager, runtimesettings.New(db, os.LookupEnv), b.Name, logger)),
			// Point-in-time restore (baseBackupRunner/pitrRunner just
			// above): manual base-backup trigger and the actual PITR
			// restore endpoint.
			api.WithBaseBackupRunner(baseBackupRunner),
			api.WithPITRRestoreRunner(pitrRunner),
			api.WithMySQLPITRRestoreRunner(newMySQLPITRRunner(db, creds, dbRT, routedStorage(agentRegistry), logger)),
			api.WithMongoPITRRestoreRunner(&backup.MongoPITRRunner{
				Store:      db,
				Secrets:    creds,
				Downloader: routedStorage(agentRegistry),
				Lister:     backup.S3Lister{},
				Restorer:   &backup.ContainerRestorer{Runtime: dbRT, Fences: d.db},
				Runtime:    dbRT,
				Identities: backupIdentities(backupRunner),
				Nudge:      engine.Nudge,
			}),
			api.WithMajorUpgrader(newMajorUpgradeRunner(db, creds, newLocalOnlyDBRuntime(client, d.db, func(nodeID string) (docker.Runtime, error) {
				return resolveNodeTransport(client, agentRegistry, nodeID)
			}, "a major version upgrade"), engine.Nudge, logger)),
		)
		// Optional: without a dial address the
		// operator loses the assistant, not the control plane.
		if dial := dashboardDialAddr(httpAddr()); dial != "" {
			engine := setupAIAssistantEngine(context.Background(), db, secretsManager, dial, b.Name, logger)
			opts = append(opts, api.WithAIEngine(engine))
		}
	}
	if d.failureSummaries != nil {
		opts = append(opts, api.WithDeployAISummaries(d.failureSummaries))
	}
	if builder != nil {
		opts = append(opts, api.WithBuilder(builder))
	}
	if d.buildClient != nil {
		opts = append(opts, api.WithAppBuildCache(d.buildClient))
	}
	if manifestCfg, err := loadGitHubAppManifestConfig(); err != nil {
		logger.Error("load github app manifest config failed, using defaults", slog.String("error", err.Error()))
	} else {
		opts = append(opts, api.WithGitHubAppManifestConfig(manifestCfg))
	}
	opts = append(opts, api.WithChangelog(loadChangelog(logger)), api.WithUpgradeHistory(db), api.WithSelfUpgrade(db, nil))
	if cu := newContainerUpgrader(dataDir, db, b, logger); cu != nil {
		opts = append(opts, api.WithContainerSelfUpgrade(cu))
		go cu.closeLostUpgrades(signatureCtx(d.ctx))
	}
	reapAbandonedUpgrades(dataDir, db, logger)

	modelSvc, modelGateway, _ := modelWiring(db, secretsManager)
	wireModelPreflight(modelSvc, client, b.ShortName, logger)
	modelSvc.SetEngineMetricsReader(telemetryDB)
	if engine != nil {
		modelGateway.SetWakeHook(engine.Nudge)
	}
	opts = append(opts, api.WithModels(modelSvc), api.WithHostHardening(hostdiag.CheckHardening), api.WithHostActions(hostactions.System{}))
	opts = append(opts, api.WithMeshSettings(db), api.WithServerProfile(db), api.WithFixit(db), api.WithBuildPerformance(db))
	if client != nil {
		opts = append(opts, api.WithGPUHostDiagnoser(func(ctx context.Context) gpu.HostDiagnosis {
			return gpu.DiagnoseHost(ctx, gpu.ExecRunner{}, client, nil)
		}))
	}
	rt := api.NewRouter(logger, b, db, opts...)
	db.SetChangeNotifier(rt.NoteStoreChange)
	deploy.SetDefaultSnapshot(rt)
	deploy.SetDefaultResolvedPolicy(rt)
	if alertingDB != nil {
		alertingDB.SetHistoryNotifier(rt.NoteInboxChange)
		alertingDB.SetHistoryItemNotifier(rt.NoteInboxItem)
	}
	rt.RecoverMailHolds(context.Background())
	rt.RecoverKeepFilesHolds(context.Background())
	go rt.ResumeDataRecovery(context.Background()) //nolint:gosec // a resumed run outlives boot, like one started by a request
	// The writer flushes when the process context ends, and on its own interval until then.
	auditCtx := d.ctx
	if auditCtx == nil {
		auditCtx = context.Background()
	}
	_ = startDatabaseAudit(auditCtx, rt, db, logger)
	if builder != nil {
		// Spec file deploys (webhook, git push, builds) admit host ports like POST /apps.
		builder.SetPortAdmitter(rt)
		builder.SetNameAdmitter(rt)
		builder.SetHelperImageAdmitter(rt)
		builder.SetPolicyAdmitter(rt)
		builder.SetMountAdmitter(rt)
	}
	wireBindMountSettings(rt)
	if secretsManager != nil {
		liveSecretConns.Store(wireSecretConnections(rt, db, secretsManager, logger))
	}
	// Push builds share the API's post build cache quota hook.
	if wh, ok := webhookHandler.(interface{ OwnsDeployAttempt(string) bool }); ok {
		rt.AddDeployOwner(wh.OwnsDeployAttempt)
	}
	if wh, ok := webhookHandler.(interface{ SetAfterBuildFinish(func(string)) }); ok {
		wh.SetAfterBuildFinish(rt.AfterBuildFinish)
	}
	apiChain := rt.Handler()
	shell := rt.WithHSTS(rt.DashboardAuthGate(apiChain, web.HandlerWithPublicURL(b, previewURL(db))))
	return api.IngressHopMiddleware(api.ObserveTunnelProbe(rt.StatusHostHandler(modelGateway.Middleware(composeMux(apiChain, webhookHandler, shell))))), rt
}

// previewURL reads the saved dashboard URL live, then the env override; never a guessed address.
func previewURL(db *store.DB) web.PublicURLFunc {
	return func(ctx context.Context) string {
		if db != nil {
			if u, err := db.GetDashboardURL(ctx); err == nil && u != "" {
				return u
			}
		}
		return os.Getenv("APP_DASHBOARD_URL")
	}
}

// Registers /healthz explicitly: otherwise it falls through to the SPA and probers get HTML instead of JSON.
func composeMux(apiHandler http.Handler, webhookHandler http.Handler, webHandler http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/healthz", apiHandler)
	mux.Handle("/readyz", apiHandler)
	mux.Handle("/metrics", apiHandler)
	mux.Handle("/.well-known/jwks.json", apiHandler)
	// Exact paths only: /oauth/consent and /oauth/complete stay dashboard pages.
	for _, path := range remoteMCPPaths {
		mux.Handle(path, apiHandler)
	}
	mux.Handle("/api/", apiHandler)
	mux.Handle("/ofrep/", apiHandler)
	mux.Handle("/public/", apiHandler)
	mux.Handle("/gate/", apiHandler)
	mux.Handle("/s/", shareLinkHandler(apiHandler, webHandler))
	mux.Handle("/secret-request/", tokenPageHandler(webHandler))
	mux.Handle("/mail/unsubscribe", apiHandler)
	// The ingress catch-all dials this exact path; without it the SPA would answer 200.
	mux.Handle(ingressdriver.DiagnosticPath, apiHandler)
	if webhookHandler != nil {
		mux.Handle("POST /webhook", webhookHandler)
	}
	mux.Handle("/", webHandler)
	return mux
}

// remoteMCPPaths are the remote MCP endpoint and its OAuth server, all served by the API router.
var remoteMCPPaths = []string{
	"/mcp", "/oauth/authorize", "/oauth/token",
	"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp",
	"/.well-known/oauth-authorization-server",
}

// tokenPageHandler serves a page whose URL holds a token: not indexed, cached or sent as a referrer.
func tokenPageHandler(webHandler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		anon := r.Clone(r.Context())
		anon.Header.Del("Cookie")
		webHandler.ServeHTTP(w, anon)
	})
}

// shareLinkHandler serves the SPA page for a browser opening /s/{token} and the API for
// everything else. The page load never touches the share: only the page's POST consumes it.
func shareLinkHandler(apiHandler, webHandler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept := r.Header.Get("Accept")
		if r.Method != http.MethodGet || !strings.Contains(accept, "text/html") || strings.Contains(accept, "application/json") {
			apiHandler.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// Served anonymously so a stale session cookie cannot redirect the recipient to sign in.
		anon := r.Clone(r.Context())
		anon.Header.Del("Cookie")
		webHandler.ServeHTTP(w, anon)
	})
}
