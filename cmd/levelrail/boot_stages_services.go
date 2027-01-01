// tag: 636547c7143a

package main

import (
	"context"

	"fmt"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/instantundo"
	"github.com/glincker/levelrail/internal/nodepreflight"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/cloudconn"
	"github.com/glincker/levelrail/internal/cloudiac"
	"github.com/glincker/levelrail/internal/deployurls"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/hostdisk"
	"github.com/glincker/levelrail/internal/iac"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/loadbalancer"
	"github.com/glincker/levelrail/internal/mailcert"
	"github.com/glincker/levelrail/internal/models"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	databasereconcile "github.com/glincker/levelrail/internal/reconcile/database"
	ingressreconcile "github.com/glincker/levelrail/internal/reconcile/ingress"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/termrec"
	"github.com/glincker/levelrail/internal/tunnelpeer"
	"github.com/glincker/levelrail/internal/webhook"
)

// buildRunners builds the backup and scheduled task runners.
func (s *bootState) buildRunners() error {
	logger := s.logger
	agentRegistry := s.agentRegistry
	b := s.b
	client := s.client
	db := s.db
	secretsManager := s.secretsManager
	// Shared by the manual trigger and the scheduler; nil without a master key.
	var backupRunner *backup.Runner
	// backupVerifyRunner, like backupRunner above, is shared between the
	// manual verify trigger (api.WithBackupVerifier) and the scheduler's
	// automatic post-backup check below.
	var backupVerifyRunner *backup.VerifyRunner
	if creds := backupCreds(db, secretsManager); creds != nil {
		volumeRestic = &backup.Restic{
			Runtime:     client,
			Secrets:     creds,
			LocalRootFn: backup.ResolvedLocalRoot,
			Shares:      db,
			Image: func(ctx context.Context) string {
				if s.apiRouter == nil || s.apiRouter.RuntimeSettings() == nil {
					return ""
				}
				return s.apiRouter.RuntimeSettings().String(ctx, runtimesettings.KeyBackupResticImage)
			},
		}
		backupRunner = &backup.Runner{
			Restic:  volumeRestic,
			Store:   db,
			Secrets: creds,
			Dumper:  &backup.ContainerDumper{Runtime: databaseRuntime(db, client, agentRegistry)},
			// Shared by database and service volume backups, so both use one upload, history, and scheduling pipeline.
			VolumeArchiver:    &backup.ContainerVolumeArchiver{Runtime: client},
			ArchiveExcludes:   mailKeyBackupExcludes(db),
			SqliteSnapshotter: &backup.ContainerSqliteSnapshotter{Runtime: client},
			Uploader:          routedStorage(agentRegistry),
			Cancels:           &backup.RunCancels{},
		}
		backupRunner.Nodes = appVolumeNodes(db, client, agentRegistry)
		backupVerifyRunner = &backup.VerifyRunner{
			Store:      db,
			Secrets:    creds,
			Downloader: routedStorage(agentRegistry),
		}
		volumeBackupOpts, err := newVolumeBackupOptions(db, client, agentRegistry, logger, func() *runtimesettings.Service {
			if s.apiRouter != nil {
				return s.apiRouter.RuntimeSettings()
			}
			return nil
		})
		if err != nil {
			return err
		}
		backupRunner.Volume = volumeBackupOpts
		backupVerifyRunner.Identities = backupIdentities(backupRunner)
	}

	// Shared by the manual trigger and the cron loop; needs no master key since exec'd commands carry no credential.
	jobLimits := scheduledtask.LimitsFromEnv(os.LookupEnv)
	// Runs start after the router exists; its shared service sees saves at once, the boot copy never would.
	bootHistorySettings := runtimesettings.New(db, os.LookupEnv)
	scheduledTaskRunner := &scheduledtask.Runner{
		Apps:    db,
		Runs:    db,
		History: db,
		Limits:  jobLimits,
		HistoryKeepFn: func(c context.Context) int {
			settings := bootHistorySettings
			if s.apiRouter != nil && s.apiRouter.RuntimeSettings() != nil {
				settings = s.apiRouter.RuntimeSettings()
			}
			return settings.Int(c, runtimesettings.KeyScheduledTasksHistoryKeep)
		},
		OutputCapFn: func(c context.Context) int {
			settings := bootHistorySettings
			if s.apiRouter != nil && s.apiRouter.RuntimeSettings() != nil {
				settings = s.apiRouter.RuntimeSettings()
			}
			return settings.Int(c, runtimesettings.KeyScheduledTasksMaxOutputBytes)
		},
		Paused: func(c context.Context, task store.ScheduledTask) string {
			return composeJobFreezeReason(c, db, logger, task.ServiceName, time.Now())
		},
		AppSleep:   db,
		NamePrefix: b.ShortName,
		Resolver: func(nodeID string) (docker.Runtime, error) {
			return resolveNodeTransport(client, agentRegistry, nodeID)
		},
		Logger: logger,
	}
	if secretsManager != nil {
		scheduledTaskRunner.Secrets = secretsManager
	}
	s.backupRunner = backupRunner
	s.backupVerifyRunner = backupVerifyRunner
	s.scheduledTaskRunner = scheduledTaskRunner
	s.functionQueue = &functions.Queue{Store: db, Apps: db, Holds: db, Policy: functionQueuePolicy(runtimesettings.New(db, os.LookupEnv)),
		Config: functions.TriggerConfigFromEnv(os.LookupEnv), Logger: logger}
	return nil
}

// startBuildAndIngress builds the pipeline, reconcile engine, ingress driver and plugins.
func (s *bootState) startBuildAndIngress() {
	ctx, logger := s.ctx, s.logger
	agentDataDir := s.agentDataDir
	agentRegistry := s.agentRegistry
	b := s.b
	client := s.client
	db := s.db
	deployDispatcher := s.deployDispatcher
	deployRecorder := s.deployRecorder
	guard := s.guard
	secretsManager := s.secretsManager
	telemetryDB := s.telemetryDB
	supplyChainSvc := newSupplyChainService(ctx, logger, db, client, agentDataDir, b.ShortName)

	builder, buildLimiter, closeBuilder, err := loadBuilder(ctx, logger, db, telemetryDB, secretsManager, agentRegistry, s.hostReports, supplyChainSvc, guard, func(c *build.Client) { s.buildClient = c }, func(d build.Driver) {
		// Buildah keeps its own image storage, so builds prune and the janitor must see it too.
		if src, ok := d.(docker.BuildCacheAdmin); ok && d.Describe().Name != build.DriverBuildKit {
			client.SetBuildCacheSource(src)
		}
	})
	if err != nil {
		// Non-fatal: the control plane still starts, with build-dependent paths unavailable.
		logger.Warn("builder not configured: git webhook deploys and manual build trigger are both unavailable", slog.String("error", err.Error()))
	}
	if closeBuilder != nil {
		s.later(func() {
			if cerr := closeBuilder(); cerr != nil {
				logger.Error("closing build client", slog.String("error", cerr.Error()))
			}
		})
	}

	// Stage rows go to the state store; the tail size is read live so a settings change applies to the next build.
	deployRecorder.SetStages(db, func() int {
		if s.apiRouter != nil && s.apiRouter.RuntimeSettings() != nil {
			return s.apiRouter.RuntimeSettings().Limit(ctx, runtimesettings.KeyBuildStageLogTailLines)
		}
		return runtimesettings.ClampLimit(runtimesettings.KeyBuildStageLogTailLines, 0)
	})

	// Created before the router and webhook handler, which both need it; safe to call before Run starts.
	engine := reconcile.NewEngine(logger)

	webhookHandler, err := loadWebhookHandler(logger, b, db, deployRecorder, deployDispatcher, builder, engine)
	if err != nil {
		// Non-fatal, like the other optional wiring: only the git-push path is unavailable.
		logger.Info("git webhook deploys are off until a repo, webhook secret and image repo are configured", slog.String("reason", err.Error()))
	}

	ingressDriver := ingressdriver.New(logger)
	if _, err := ingressdriver.ImportFileCerts(ctx, db, ingressdriver.LegacyStorageDir(), logger); err != nil {
		logger.Warn("importing legacy certificate storage failed, domains may re-issue", slog.String("error", err.Error()))
	}
	purgeStaleIssuerCerts(ctx, db, logger)
	s.later(func() {
		if cerr := ingressDriver.Stop(context.Background()); cerr != nil {
			logger.Error("stopping ingress driver", slog.String("error", cerr.Error()))
		}
	})

	pluginMgr := setupPlugins(ctx, logger, b, db, client, agentDataDir)
	s.supplyChainSvc = supplyChainSvc
	s.builder = builder
	s.buildLimiter = buildLimiter
	s.engine = engine
	s.webhookHandler = webhookHandler
	s.ingressDriver = ingressDriver
	s.pluginMgr.Store(pluginMgr)
}

// wireRouter builds the API router and attaches late-bound services.
func (s *bootState) wireRouter() {
	ctx, stop, logger := s.ctx, s.stop, s.logger
	agentCA := s.agentCA
	agentDataDir := s.agentDataDir
	agentRegistry := s.agentRegistry
	agentServer := s.agentServer
	alertingDB := s.alertingDB
	b := s.b
	backupRunner := s.backupRunner
	backupVerifyRunner := s.backupVerifyRunner
	buildLimiter := s.buildLimiter
	builder := s.builder
	client := s.client
	db := s.db
	deployDispatcher := s.deployDispatcher
	deployRecorder := s.deployRecorder
	emailSender := s.emailSender
	engine := s.engine
	guard := s.guard
	hostReports := s.hostReports
	ingressDriver := s.ingressDriver
	logBroadcaster := s.logBroadcaster
	masterKeyFilePath := s.masterKeyFilePath
	pluginMgr := s.pluginMgr.Load()
	pushVAPIDPublicKey := s.pushVAPIDPublicKey
	scheduledTaskRunner := s.scheduledTaskRunner
	secretsManager := s.secretsManager
	telemetryDB := s.telemetryDB
	webhookHandler := s.webhookHandler
	s.cloudflareHub = s.newCloudflareHub()
	apiHandler, apiRouter := rootHandler(rootDeps{
		pendingStages: s.pending.List, ctx: ctx,
		logger: logger, b: b, db: db, telemetryDB: telemetryDB, alertingDB: alertingDB,
		secretsManager: secretsManager, cloudflareHub: s.cloudflareHub, masterKeyFilePath: masterKeyFilePath, webhookHandler: webhookHandler,
		client: client, builder: builder, buildClient: s.buildClient, deployRecorder: deployRecorder, logBroadcaster: logBroadcaster,
		deployDispatcher: deployDispatcher, actionLinks: s.actionLinks, failureSummaries: s.failureSummaries, backupRunner: backupRunner, backupVerifyRunner: backupVerifyRunner,
		agentRegistry: agentRegistry, agentCAFingerprint: agentCA.Fingerprint(), agentCANotAfter: agentCA.NotAfter(), emailSender: emailSender,
		scheduledTaskRunner: scheduledTaskRunner, functionQueue: s.functionQueue, engine: engine, ingressDriver: ingressDriver,
		pushVAPIDPublicKey: pushVAPIDPublicKey,
	})
	apiHandler = wrapDesktopMode(logger, db, apiRouter, apiHandler)
	apiRouter.WarmTrustRoot()
	if buildLimiter != nil {
		apiRouter.SetBuildLoad(buildLimiter)
		apiRouter.SetBuildRunnerNodes(buildRunnerNodeSource(db, agentRegistry, hostReports))
		apiRouter.SetBuilderProber(api.NewBuilderProber(agent.NewBuildDispatcher(agentRegistry)))
		build.SetQueueGate(apiRouter.BuildQueueGate())
	}
	if wh, ok := webhookHandler.(*webhook.Handler); ok {
		wh.UseSourceCache(apiRouter.SourceCache())
	}
	if pluginMgr != nil {
		apiRouter.SetPluginManager(pluginMgr)
		market := setupPluginMarketplace(logger, db, pluginMgr)
		market.SetFetchers(plugin.MirroredIndex(apiRouter.DownloadMirror, plugin.FetchIndex), plugin.Mirrored(apiRouter.DownloadMirror, plugin.Fetch))
		apiRouter.SetPluginMarketplace(market)
	}
	apiRouter.SetRestarter(api.Restarter{
		Supervised: restartSupervised(os.LookupEnv, fileExists),
		Trigger:    func() { s.restartRequested.Store(true); stop() },
	})
	apiRouter.SetControlPlaneProbe(api.ControlPlaneProbe{DB: db, Reconcile: engine.Stats, ResyncInterval: resyncInterval, Lag: engine.Lag, Telemetry: telemetryDB, MemoryLimit: footprint.CurrentMemoryLimit(), Integrity: s.integrity, Guard: engine.Guard(), AppCount: db.CountApps})
	safego.Go("sqlite wal maintenance", func() { db.RunWALMaintenance(ctx) })
	configureNodeCerts(apiRouter, agentServer, agentServer, agentServer)
	apiRouter.SetMigrationAgent(s.migrationAgent)
	// Per-project image signing policies live in the store; without this the routes answer 501.
	apiRouter.SetImageSigning(db)
	apiRouter.SetBuildAttestations(db)
	// A nil manager must stay a nil interface, so required recording fails closed.
	var recordingKeys termrec.Keys
	if secretsManager != nil {
		recordingKeys = secretsManager
	}
	s.later(startTerminalRecording(ctx, apiRouter, db, recordingKeys, logger))
	setupEdgeFirewall(ctx, logger, b, apiRouter, secretsManager)
	setupIaCPlanHashKey(secretsManager)
	setupCloudEngine(ctx, db, secretsManager, apiRouter.RuntimeSettings, agentDataDir)
	apiRouter.SetNodeHostReports(hostReports)
	apiRouter.SetNodeOnboarding(s.onboardingReports, nodepreflight.ConfigFromEnv(os.LookupEnv))
	gateSecret := setupBuiltinGate(ctx, logger, apiRouter)
	apiRouter.SetDockerGuard(guard.Controller)
	// Finishes and audits OS updates a previous process was still watching.
	apiRouter.StartNodePatchAdoption(ctx)
	apiRouter.StartPatchWindows(ctx)
	apiRouter.StartSSHUndoWatch(ctx)
	apiRouter.SetDiskHost(hostdisk.System{})
	safego.Go("disk health", func() { apiRouter.RunDiskHealth(ctx) })
	setupLogArchive(ctx, logger, db, telemetryDB, secretsManager, apiRouter)
	setupDataExport(ctx, logger, b, db, telemetryDB, secretsManager, logBroadcaster, apiRouter)
	setupEventWebhooks(ctx, logger, b, db, secretsManager, apiRouter)
	if alertingDB != nil {
		alertingDB.SetAttemptSink(apiRouter.WebhookAttemptSink())
	}
	startScheduledMaintenance(ctx, logger, db, alertingDB, deployDispatcher, apiRouter)
	startNodeMaintenance(ctx, logger, db, alertingDB, apiRouter)
	startKeyLifecycle(ctx, logger, db, secretsManager, alertingDB, deployDispatcher, apiRouter)
	setupCleanup(ctx, logger, db, alertingDB, deployDispatcher, apiRouter)
	startDiskGuard(ctx, logger, agentDataDir, alertingDB, deployDispatcher, apiRouter, db)
	safego.Go("nas health watcher", func() { apiRouter.RunNASHealthWatcher(ctx, channelNotice(alertingDB, deployDispatcher)) })
	setupCompliance(ctx, logger, db, secretsManager, agentDataDir, apiRouter)
	startHeldDeployReleaser(ctx, logger, db, apiRouter)
	startCanaryReconciler(ctx, logger, db, apiRouter)
	startStackDrift(ctx, logger, db, apiRouter)
	apiRouter.StartStackSync(ctx)
	apiRouter.StartProxyRepos(ctx)
	// Both default to off, so they cost nothing until the operator turns them on.
	lazySettings := apiRouter.RuntimeSettings()
	// The shared service sees API and CLI writes at once; the boot copy would not.
	lazyWakeSettings.Store(lazySettings)
	startWhenUsed(ctx, logger, "iac drift check", settingPositive(lazySettings, runtimesettings.KeyIaCDriftIntervalSecs), func() { apiRouter.StartIaCDriftCheck(ctx) })
	apiRouter.StartTimeMachine(ctx)
	startLinking(ctx, logger, db, secretsManager, lazySettings, apiRouter.SetServerLinks)
	apiRouter.StartTLSServedCheck(ctx)
	startWhenUsed(ctx, logger, "app key usage", anyRows(db.ListDomainKeyGates), func() { apiRouter.StartAppKeyUsage(ctx) })
	startWhenUsed(ctx, logger, "network device checks", anyRows(db.ListNetworkDevices), func() { apiRouter.StartNetworkDeviceChecks(ctx) })
	startWhenUsed(ctx, logger, "snmp sampling", anyRows(db.ListNetworkDevices), func() { apiRouter.StartSNMPSampling(ctx) })
	startWhenUsed(ctx, logger, "tls digest", settingOn(lazySettings, runtimesettings.KeyTLSDigestEnabled), func() { apiRouter.StartTLSDigest(ctx) })
	startWhenUsed(ctx, logger, "error tracking sync", anyRows(db.TrackingWork), func() { apiRouter.StartTrackingSync(ctx) })
	apiRouter.StartTLSLibraryRequestExpiry(ctx)
	apiRouter.StartBranchExpiry(ctx)
	apiRouter.StartProviderCapabilityRecheck(ctx)
	apiRouter.StartSplitTesting(ctx)
	cpDR := setupControlPlaneDR(ctx, logger, db, secretsManager, masterKeyFilePath, agentDataDir, apiRouter)
	var pipelineLoads func() []build.NodeLoad
	if buildLimiter != nil {
		pipelineLoads = buildLimiter.Load
	}
	pipelineSlots := func(c context.Context) int {
		if n, ok := buildMaxParallel(c); ok {
			return n
		}
		return derivedBuildLimits().MaxConcurrent
	}
	placer := pipelinePlacer(db, agentRegistry, hostReports, runtimesettings.New(db, os.LookupEnv), pipelineLoads, pipelineSlots)
	s.pipelineEngine = startPipelines(ctx, logger, b, db, secretsManager, client, agentRegistry, placer, builder, engine, deployDispatcher, apiRouter, agentDataDir)
	startExternalDatabaseMonitor(ctx, logger, db, secretsManager, client, agentRegistry)
	httpServer := &http.Server{
		Addr:              httpAddr(),
		Handler:           apiHandler,
		ReadHeaderTimeout: 10 * time.Second,
		// ReadTimeout bounds request bodies, not responses, so SSE streams and exec terminals are unaffected.
		// WriteTimeout is omitted: it cannot exempt long-lived streams.
		ReadTimeout: 30 * time.Second,
		IdleTimeout: 120 * time.Second,
		// Read once at start, so a saved change applies on the next restart.
		MaxHeaderBytes: runtimesettings.ClampLimit(runtimesettings.KeyAPIMaxHeaderBytes, apiRouter.RuntimeSettings().Int(ctx, runtimesettings.KeyAPIMaxHeaderBytes)),
	}
	s.apiRouter = apiRouter
	liveRouter.Store(apiRouter)
	useSharedGitSettings(apiRouter.RuntimeSettings())
	s.startTrustAnchors()
	s.gateSecret = gateSecret
	s.cpDR = cpDR
	s.httpServer = httpServer
}

// startMesh starts the mesh, previews, orphan reaper and ingress edge.
func (s *bootState) startMesh() error {
	ctx, logger := s.ctx, s.logger
	agentDataDir := s.agentDataDir
	agentRegistry := s.agentRegistry
	apiRouter := s.apiRouter
	b := s.b
	client := s.client
	db := s.db
	ingressDriver := s.ingressDriver
	instanceID := s.instanceID
	meshEndpoints := s.meshEndpoints
	secretsManager := s.secretsManager
	supplyChainSvc := s.supplyChainSvc
	telemetryDB := s.telemetryDB
	lbRegistry := loadbalancer.NewRegistry()
	lbRegistry.SetTrafficSource(lbTrafficSource(), telemetry.LatencyBucketsMS)
	lbStats := loadbalancer.CaddyAdminStats{Addr: ingressAdminDialAddr()}
	apiRouter.SetLoadBalancers(db, lbRegistry, lbStats)
	if experimental.Enabled(experimental.LoadBalancer) {
		safego.Go("load balancer telemetry", func() {
			runLoadBalancerTelemetry(ctx, lbRegistry, lbStats, telemetryDB, metricsCollectionInterval, logger)
		})
	}

	meshCfg, err := setupMesh(ctx, db, b, agentDataDir, agentRegistry, apiRouter.RuntimeSettings(), logger)
	if err != nil {
		// Non-fatal: a misconfigured mesh should not stop a control plane that runs fine without it.
		logger.Warn("mesh not configured", slog.String("error", err.Error()))
		apiRouter.SetMeshStartError(err)
	}
	if meshCfg != nil {
		meshEndpoints.Attach(meshCfg.coordinator, meshCfg.localNodeID)
		wireMeshWake(meshCfg, s.engine.Nudge, agentRegistry, meshEndpoints)
	} else if err == nil {
		// Only when the mesh is off, never when it failed to start.
		clearAgentMeshes(ctx, db, agentRegistry, agent.NewGRPCSink(agentRegistry, agent.WithApplyPolicy(meshApplyPolicy(apiRouter.RuntimeSettings()))), logger)
	}
	s.spreadNodes = application.NewSpreadNodeState(s.ctx)
	apiRouter.SetAppTeardownOptions(application.WithNetworkPrefix(b.ShortName), application.WithInstanceID(instanceID), application.WithSpreadNodes(s.spreadNodes), removeAnonVolumesOption(func() *runtimesettings.Service { return apiRouter.RuntimeSettings() }))
	previewLocalNodeID := ""
	if meshCfg != nil {
		previewLocalNodeID = meshCfg.localNodeID
	}
	orphanReaper := newOrphanReaper(db, client, agentRegistry, previewLocalNodeID, instanceID, b.ShortName, logger)
	db.SetNewNameGuard(orphanReaper.CheckNewName)
	apiRouter.SetOrphanReaper(orphanReaper)
	if mgr := s.pluginMgr.Load(); mgr != nil {
		mgr.SetOrphanHold(func() string { return orphanReaper.HeldOnStart(ctx) })
	}
	apiRouter.SetPrivateNetworks(privateNetworkConfig(db, client, b.ShortName, instanceID, orphanReaper.Held))
	if meshCfg != nil {
		s.later(func() { meshCfg.close() })
		apiRouter.SetLocalNodeID(meshCfg.localNodeID)
		agentRegistry.SetLocal(meshCfg.localNodeID, agent.NewLocal(client))
		apiRouter.SetMesh(meshCfg.device, meshCfg.coordinator)
		apiRouter.SetMeshHubResolver(meshCfg.hubHost)
	}
	apiRouter.SetMeshPaths(newMeshPathResolver(meshCfg, db))
	apiRouter.SetMeshPeerStatus(agent.NewGRPCSink(agentRegistry))
	safego.Go("engine feature check", func() { warnEngineFeatures(ctx, logger, apiRouter) })
	safego.Go("node moves", func() { apiRouter.RunNodeMoves(ctx) })
	safego.Go("node onboarding", func() { apiRouter.RunNodeOnboarding(ctx) })
	safego.Go("node failure", func() { apiRouter.RunNodeFailure(ctx) })
	if meshCfg != nil && meshCfg.dnsServer != nil {
		qlog := newMeshDNSQueryLog(meshCfg.settings, client, logger)
		meshCfg.dnsServer.SetQueryLog(qlog)
		meshCfg.queryLog = qlog
		persistMeshDNSQueryLog(ctx, qlog, meshCfg.settings, filepath.Join(agentDataDir, "dns-query-log.json"), logger)
		apiRouter.SetDNSQueryLog(qlog)
		egressFlusher := persistEgressDryRunLog(ctx, qlog, db, meshCfg.settings, logger)
		apiRouter.SetEgressDryRunLog(db)
		apiRouter.SetEgressDryRunFlush(egressFlusher.Flush)
		s.later(func() {
			if err := egressFlusher.Flush(context.WithoutCancel(ctx)); err != nil {
				logger.Warn("mesh dns: final egress dry run save failed", slog.String("error", err.Error()))
			}
		})
	}
	// Resolved once: the bridge gateway IP does not change while the process runs.
	meshDNSAddr := containerDNSAddr(ctx, client, meshCfg, logger)
	if meshCfg != nil && meshCfg.resolver != nil && meshCfg.settings != nil {
		gwDNS := newMeshGatewayDNS(client, meshCfg, meshDNSAddr, strings.ToLower(b.ShortName)+"-mesh-dns", logger)
		if meshCfg.dnsServer != nil {
			gwDNS.gw.SetQueryLog(meshCfg.queryLog)
		}
		meshCfg.gatewayDNS = gwDNS
		apiRouter.SetMeshDNSStatus(gwDNS.status)
		safego.Go("mesh gateway dns", func() { gwDNS.run(ctx) })
	}
	if meshDNSAddr != "" && meshCfg != nil && meshCfg.resolver != nil {
		apiRouter.SetMeshZone(meshCfg.resolver.Zone())
	}
	if meshCfg != nil && meshCfg.resolver != nil {
		apiRouter.SetMeshDatabaseZone(meshCfg.resolver.Zone())
	}

	previewManager := newPreviewManager(ctx, logger, db, client, agentDataDir, b.ShortName, previewLocalNodeID)
	apiRouter.SetPreview(previewManager)
	apiRouter.SetSupplyChain(supplyChainSvc)
	startBaseImageChecks(ctx, logger, db, supplyChainSvc, apiRouter)
	apiRouter.SetSecretScan(newSecretScanService(db, logger))

	janitorEngine := apiRouter.NewJanitor(db, client)

	edge, err := loadIngressEdge(logger, b)
	if err != nil {
		return fmt.Errorf("ingress edge settings: %w", err)
	}
	edgeInfo := edge.doctorInfo()
	edgeInfo.Snapshot = setupIngressSnapshot(ctx, logger, ingressDriver, db, secretsManager, edge)
	edgeInfo.LiveMaxBodyBytes = edge.liveMaxBodyBytes(db, logger, apiRouter.RuntimeSettings)
	edgeInfo.LiveTrustedProxies = edge.liveTrustedProxies(db, logger, apiRouter.RuntimeSettings)
	// Publish before the first reconcile pass so the API trusts the saved list from boot.
	edgeInfo.LiveTrustedProxies(ctx)
	apiRouter.SetDoctorIngressEdge(edgeInfo)
	apiRouter.SetIngressResilience(api.IngressResilience{
		Status:  ingressDriver.SnapshotStatus,
		Verify:  ingressDriver.VerifySnapshot,
		SaveNow: ingressDriver.SaveSnapshotNow,
		CertKeys: func(ctx context.Context) (int, error) {
			keys, err := db.ListCertStorageKeys(ctx, "certificates", true)
			return len(keys), err
		},
	})
	proxySyncer := newProxySyncer(b, db, logger, proxyContainerExec{rt: client})
	apiRouter.SetProxyIntegration(proxySyncer, db, proxyVerifyTimeout(logger))
	routeCheck := newRouteCheck(logger)
	apiRouter.SetProxyRouteCheck(routeCheck)
	wireDiagnostic(ctx, apiRouter, edge.hardening, proxySyncer, logger)
	apiRouter.ResumeCutoverRuns(ctx)
	safego.Go("takeover resume", func() { apiRouter.ResumeTakeover(ctx) })
	s.lbRegistry = lbRegistry
	s.meshCfg = meshCfg
	s.meshDNSAddr = meshDNSAddr
	s.previewManager = previewManager
	s.orphanReaper = orphanReaper
	s.janitorEngine = janitorEngine
	s.edge = edge
	s.proxySyncer = proxySyncer
	s.routeCheck = routeCheck
	return nil
}

// startReconciler attaches the desired-state source to the reconcile engine.
func (s *bootState) startReconciler() {
	ctx, logger := s.ctx, s.logger
	agentRegistry := s.agentRegistry
	b := s.b
	client := s.client
	db := s.db
	edge := s.edge
	engine := s.engine
	gateSecret := s.gateSecret
	ingressDriver := s.ingressDriver
	instanceID := s.instanceID
	janitorEngine := s.janitorEngine
	lbRegistry := s.lbRegistry
	meshCfg := s.meshCfg
	meshDNSAddr := s.meshDNSAddr
	orphanReaper := s.orphanReaper
	previewManager := s.previewManager
	proxySyncer := s.proxySyncer
	routeCheck := s.routeCheck
	scheduledTaskRunner := s.scheduledTaskRunner
	secretsManager := s.secretsManager
	telemetryDB := s.telemetryDB
	engine.SetStore(db)
	gate := newDeployGate(logger, db, client, b.ShortName, meshLocalNodeID(meshCfg))
	s.apiRouter.SetInstantUndoStatus(gate.drain, instantundo.ConfigFromEnv(os.LookupEnv))
	wireImageGuard(ctx, s.apiRouter, db, client, s.agentRegistry, gate, b.ShortName, meshLocalNodeID(meshCfg), s.instanceID, logger)
	databasereconcile.SetPoolerImageSource(func() string {
		if svc := s.apiRouter.RuntimeSettings(); svc != nil {
			return svc.String(context.Background(), runtimesettings.KeyDatabasesPoolerImage)
		}
		return ""
	})
	restartBackoff := s.crashBackoff(logger)
	restartBackoff.SetLive(restartBackoffLive(logger, func() *runtimesettings.Service { return s.apiRouter.RuntimeSettings() }))
	wireRestartQuarantine(ctx, restartBackoff, db, s.alertingDB, logger)
	s.apiRouter.SetCrashBreaker(restartBackoff)
	agentTunnels := startAgentTunnels(s.agentServer, dataDirFromEnv(), logger, s.later)
	if agentTunnels != nil {
		s.apiRouter.SetAgentTunnels(agentTunnels.Capable)
	}
	var dockerAPI application.DockerAPISockets
	if gs := newDockerAPIGrants(ctx, logger, func() *runtimesettings.Service { return s.apiRouter.RuntimeSettings() }); gs != nil {
		dockerAPI = gs
		s.later(gs.Close)
	}
	workloadIdentity := newWorkloadIdentity(ctx, db, dataDirFromEnv(), func() *runtimesettings.Service { return s.apiRouter.RuntimeSettings() }, logger)
	// The ingress adds or drops its tunnel handler, so a switch must not wait for the resync.
	tunnelpeer.SetOnToggle(func() { engine.NudgeController("ingress") })
	sourceDeps := dynamicSourceDeps{
		onboardingReports:            s.onboardingReports,
		dockerAPI:                    dockerAPI,
		workloadIdentity:             workloadIdentity,
		spreadPlan:                   routerSpreadPlanner(s.apiRouter),
		agentTunnels:                 agentTunnels,
		deployGate:                   gate,
		orphanReaper:                 orphanReaper,
		janitor:                      janitorEngine,
		ingressEdge:                  edge,
		runtimeSettings:              func() *runtimesettings.Service { return s.apiRouter.RuntimeSettings() },
		db:                           db,
		runtime:                      client,
		driver:                       ingressDriver,
		logger:                       logger,
		telemetryDB:                  telemetryDB,
		secretsManager:               secretsManager,
		agentRegistry:                agentRegistry,
		heartbeatTimeout:             nodeHeartbeatTimeout(),
		meshCfg:                      meshCfg,
		meshDNSAddr:                  meshDNSAddr,
		databaseSlowQueryThresholdMs: databaseSlowQueryThresholdMs(logger),
		dashboardDial:                dashboardDialAddr(httpAddr()),
		gateSecret:                   gateSecret,
		routeCheck:                   routeCheck,
		networkPrefix:                b.ShortName,
		firewallRulePrefix:           b.RuleCommentPrefix(),
		instanceID:                   instanceID,
		livenessTracker:              s.liveness(),
		imageIDs:                     application.NewImageIDCache(reconcile.FullResyncFromEnv(os.Getenv)),
		snapNodes:                    application.NewSnapshotNodes(),
		restartBackoff:               restartBackoff,
		handoffBackoff:               application.NewHandoffBackoff(),
		retainedDeploys:              &deployurls.Guard{Store: db, Max: deployurls.MaxUnreadyFromEnv(os.Getenv)},
		publicHost:                   publicHost(),
		livePublicHosts:              s.apiRouter.AutoHostAddresses,
		appPublicURL:                 s.apiRouter.AppPublicURL,
		ingressHTTPSAddr:             ingressHTTPSAddr(),
		ingressHTTPAddr:              ingressHTTPAddr(),
		httpRedirect:                 httpRedirectEnabled(ingressHTTPAddr(), edge.inherited, s.ingressDriver.OwnsPort, logger),
		models:                       newModelDeps(),
		lbRegistry:                   lbRegistry,
		proxySyncer:                  proxySyncer,
		previewNotifier:              previewManager,
		staleRouteMaxAge: func() time.Duration {
			return s.apiRouter.RuntimeSettings().Duration(context.Background(), runtimesettings.KeyStaleRouteMaxAge)
		},
		stableSleepRoutes: func(c context.Context) bool {
			return s.apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyIngressStableSleepRoutes)
		},
		dns01BehindNAT: s.apiRouter.ServerBehindNAT,
		dns01Zone:      s.apiRouter.AutoDNS01Zone,
		dns01HubToken:  hubDNSToken(s.cloudflareHub),

		dns01HubTokenFor: hubDNSTokenFor(s.cloudflareHub),
		dns01AllHosts: func(c context.Context) bool {
			return s.apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyIngressDNS01AllHosts)
		},
		previewWildcard: func(c context.Context) ingressreconcile.PreviewWildcardState {
			domain, confirmed, keep, hosts := s.apiRouter.PreviewWildcardState(c)
			return ingressreconcile.PreviewWildcardState{Domain: domain, Confirmed: confirmed, Keep: keep, Hosts: hosts}
		},
		previewGateRequired: s.apiRouter.PreviewGateRequiredServices,
		lanDomain: func(c context.Context) string {
			return s.apiRouter.RuntimeSettings().String(c, runtimesettings.KeyIngressLANDomain)
		},
		internalSuffixes: func(c context.Context) []string {
			return s.apiRouter.RuntimeSettings().List(c, runtimesettings.KeyIngressInternalSuffixes)
		},
		fallbackCerts: func(c context.Context) string {
			return s.apiRouter.RuntimeSettings().String(c, runtimesettings.KeyIngressFallbackCerts)
		},
		issueWildcardDNS: func(c context.Context) bool {
			return s.apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyIngressIssueForWildcardDNSHosts)
		},
		deployWindows: func(c context.Context) deploysafety.Windows {
			return deployWindowsFrom(c, s.apiRouter.RuntimeSettings())
		},
		restartPolicy: func(c context.Context) string {
			return s.apiRouter.RuntimeSettings().String(c, runtimesettings.KeyContainersRestartPolicy)
		},
		elevatedCaps: func(c context.Context) bool {
			return s.apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyTemplatesCapNetAdmin)
		},
		hostNetworkGrant: func(c context.Context) bool {
			return s.apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyTemplatesCapHostNetwork)
		},
		devicesGrant: func(c context.Context) bool {
			return s.apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyTemplatesCapDevices)
		},
		startAfterTimeout: func(c context.Context) time.Duration {
			return s.apiRouter.RuntimeSettings().Duration(c, runtimesettings.KeyAppsStartAfterTimeout)
		},
		dependsOnTimeout: func(c context.Context) time.Duration {
			return s.apiRouter.RuntimeSettings().Duration(c, runtimesettings.KeyComposeDependsOnTimeout)
		},
	}
	startUPS(ctx, s.apiRouter, sourceDeps)
	startMQTT(ctx, s.apiRouter)
	safego.Go("outage watch", func() { s.apiRouter.RunOutageWatch(ctx) })
	s.setupDNS01Check()
	sourceDeps.lanes = reconcile.NewLanes()
	sourceDeps.spreadNodes = s.spreadNodes
	engine.SetLanes(sourceDeps.lanes)
	engine.SetSource(dynamicSource(sourceDeps))
	engine.SetKeyed(application.IsServiceControllerName)
	scheduledTaskRunner.Specs = newJobSpecBuilder(sourceDeps)
	scheduledTaskRunner.Resolver = func(nodeID string) (docker.Runtime, error) {
		return resolveNodeTransport(client, agentRegistry, runtimeNodeID(sourceDeps, nodeID))
	}
	if experimental.Enabled(experimental.AIModels) {
		startLocalGPUCollector(ctx, db, client, logger)
		safego.Go("model engine metrics", func() {
			models.NewEngineMetricsCollector(db, telemetryDB, nil, logger).Run(ctx, models.EngineMetricsInterval())
		})
	}
	s.gate = gate
}

// mailKeyBackupExcludes keeps the managed mail key out of generic volume
// backups, which an API caller can download or copy files out of.
func mailKeyBackupExcludes(db *store.DB) func(context.Context, string, string) ([]string, error) {
	return func(ctx context.Context, serviceName, volumeName string) ([]string, error) {
		svc, err := db.GetDesiredService(ctx, serviceName)
		if err != nil {
			return nil, err
		}
		return mailcert.BackupExcludes(svc.TemplateID, volumeName), nil
	}
}

// setupIaCPlanHashKey keys plan hashes from the master key so they survive
// restarts and match across nodes of one install.
func setupIaCPlanHashKey(sm *secrets.Manager) {
	if key := sm.DeriveKey(iacPlanHashKeyPurpose); key != nil {
		iac.SetPlanHashKey(key)
	}
}

const iacPlanHashKeyPurpose = "iac-plan-hash"

// setupCloudEngine installs the cloud planner only with the experimental flag on.
// Image, network and limits are read per run, so empty settings fail plans as not configured.
func setupCloudEngine(ctx context.Context, db *store.DB, sm *secrets.Manager, rs func() *runtimesettings.Service, dataDir string) {
	if !experimental.Enabled(experimental.Cloud) {
		return
	}
	get := func() cloudiac.SettingsReader {
		if s := rs(); s != nil {
			return s
		}
		return nil
	}
	accounts := cloudiac.ConnectionAccounts{Conns: &cloudconn.Service{Rows: db, Providers: cloudconn.DefaultRegistry()}}
	if sm != nil {
		accounts.Sealed = sm
	}
	deps := cloudiac.TofuDeps{Runner: cloudiac.ExecRunner{}, Locks: db, Creds: accounts}
	if s := rs(); s != nil {
		if st, err := cloudiac.NewStateStore(db, sm, int64(s.Int(ctx, runtimesettings.KeyCloudStateMaxKB))*1024); err == nil {
			deps.State = st
		}
	}
	engineDir := filepath.Join(dataDir, "cloudiac")
	if filepath.IsAbs(engineDir) {
		deps.Binary = &cloudiac.LiveFetcher{Base: cloudiac.FetchConfig{DataDir: engineDir}, Limits: cloudiac.FetchLimitsFrom(get)}
	}
	runtimeName := "docker"
	if docker.DetectRuntimeSocket(os.LookupEnv).Kind == docker.RuntimeKindPodman {
		runtimeName = "podman"
	}
	base := cloudRunBase(engineDir)
	cfg := cloudiac.SettingsConfig(cloudiac.TofuConfig{WorkBase: base, Live: cloudiac.LiveSandbox(get, runtimeName)}, get)
	eng := cloudiac.NewTofuEngine(cfg, deps)
	planner := cloudiac.CloudPlannerAdapter{Engine: eng, Accounts: accounts}
	cloudiac.InstallInto(true, planner, cloudiac.PolicyAdapter{Policy: cfg.Policy})
}

// cloudRunBase prefers a tmpfs under /run so plaintext state never reaches disk; it falls back
// to the data dir, and each plan then reports that its run dir was disk backed.
func cloudRunBase(engineDir string) string {
	if fi, err := os.Stat("/run"); err == nil && fi.IsDir() {
		dir := "/run/levelrail-cloud"
		if os.MkdirAll(dir, 0o700) == nil && os.Chmod(dir, 0o700) == nil { //nolint:gosec // a directory needs the search bit
			return dir
		}
	}
	dir := filepath.Join(engineDir, "runs")
	if !filepath.IsAbs(dir) || os.MkdirAll(dir, 0o700) != nil {
		return ""
	}
	return dir
}

// crashBackoff returns the one shared restart backoff, created on first use so alerting can observe it.
func (s *bootState) crashBackoff(logger *slog.Logger) *application.RestartBackoff {
	if s.restartBackoff == nil {
		s.restartBackoff = newRestartBackoff(logger)
	}
	return s.restartBackoff
}

// liveness returns the one shared liveness tracker, created on first use so alerting can observe it.
func (s *bootState) liveness() *application.LivenessTracker {
	if s.livenessTracker == nil {
		s.livenessTracker = application.NewLivenessTracker()
		if s.db != nil {
			if err := s.livenessTracker.SetProbeStore(context.Background(), s.db, runtimesettings.MaxProbeHistory); err != nil {
				slog.Warn("boot: probe history not restored", slog.String("error", err.Error()))
			}
		}
	}
	return s.livenessTracker
}
