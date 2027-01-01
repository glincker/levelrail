// tag: 72683ce3f4e3

package main

import (
	"context"

	"errors"
	"github.com/glincker/levelrail/internal/deploysafety"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/appsleep"
	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/autoscale"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/changes"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/deployurls"
	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/dnszones"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/imageupdate"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/installping"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/napmem"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/oncall"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/scheduledeploy"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/schedulescan"
	"github.com/glincker/levelrail/internal/selfheartbeat"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/tlsowner"
	"github.com/glincker/levelrail/internal/updatecheck"
	"github.com/glincker/levelrail/internal/webhookinbox"
	"github.com/glincker/levelrail/kit/netguard"
	"github.com/glincker/levelrail/kit/upgrade"
)

// startTelemetry starts the metric and log collectors.
func (s *bootState) startTelemetry() {
	s.wireStorageSettings()
	s.startHostPressure()
	ctx, logger := s.ctx, s.logger
	agentDataDir := s.agentDataDir
	agentRegistry := s.agentRegistry
	b := s.b
	client := s.client
	db := s.db
	logBroadcaster := s.logBroadcaster
	meshCfg := s.meshCfg
	notifyClient := s.notifyClient
	telemetryDB := s.telemetryDB
	collector := telemetry.NewCollector(&multiNodeStatsSource{local: client, registry: agentRegistry}, telemetryDB, metricsCollectionInterval, logger)
	presence := telemetry.NewPresence(metricsPresenceWindow)
	if s.apiRouter != nil {
		rs := s.apiRouter.RuntimeSettings()
		presence.SetWindowSource(func() time.Duration {
			return rs.Duration(context.Background(), runtimesettings.KeyMetricsPresenceWindow)
		})
		startVolumeSizeRetention(ctx, telemetryDB, rs, logger)
	}
	collector.SetPresence(presence, metricsIdleInterval)
	collector.SetIntervalFunc(func() time.Duration {
		if s.apiRouter == nil {
			return metricsCollectionInterval
		}
		return s.apiRouter.RuntimeSettings().Duration(context.Background(), runtimesettings.KeyMetricsSampleInterval)
	})
	collector.SetReplicaSeriesCap(func() int {
		if s.apiRouter == nil {
			return 0
		}
		return s.apiRouter.RuntimeSettings().Int(context.Background(), runtimesettings.KeyMetricsMaxReplicaSeries)
	})
	collector.SetStatsLimits(func() (int, time.Duration) {
		if s.apiRouter == nil {
			return 0, 0
		}
		rs := s.apiRouter.RuntimeSettings()
		return rs.Int(context.Background(), runtimesettings.KeyMetricsStatsConcurrency),
			rs.Duration(context.Background(), runtimesettings.KeyMetricsStatsTimeout)
	})
	if s.apiRouter != nil {
		s.apiRouter.SetPresence(presence)
	}
	safego.Go("telemetry collector", func() {
		targets := telemetryTargets(db, client, agentRegistry, meshCfg, logger)
		if err := collector.Run(ctx, withModelTelemetryTargets(targets, db, client, b.ShortName)); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("telemetry collector stopped", slog.String("error", err.Error()))
		}
	})
	s.startDBStats(telemetryDB)
	s.startDBGrowth()
	var tiers runtimesettings.MetricsTiers
	if s.apiRouter != nil {
		tiers = s.apiRouter.RuntimeSettings().MetricsTiers(ctx)
	}
	var intervals func() (time.Duration, time.Duration)
	if s.apiRouter != nil {
		rs := s.apiRouter.RuntimeSettings()
		intervals = func() (time.Duration, time.Duration) {
			t := rs.MetricsTiers(context.Background())
			return t.RollupEvery, t.PruneEvery
		}
	}
	startTelemetryMaintenance(ctx, telemetryDB, metricsCollectionInterval, tiers.RollupEvery, tiers.PruneEvery, intervals, logger)

	s.startCPUTelemetry(telemetry.LocalNodeResourceID(meshLocalNodeID(meshCfg)), telemetryDB, metricsCollectionInterval)

	// Host disk and memory run with mesh off too, under the same id the usage feed reads for the local row.
	hostResourceID := telemetry.LocalNodeResourceID(meshLocalNodeID(meshCfg))
	s.startHostIOTelemetry(hostResourceID, telemetryDB, metricsCollectionInterval)
	s.startHostGPUTelemetry(hostResourceID, telemetryDB, metricsCollectionInterval)
	diskCollector := telemetry.NewHostDiskCollector(agentDataDir, hostResourceID, telemetryDB, metricsCollectionInterval, logger)
	safego.Go("host disk collector", func() {
		if err := diskCollector.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("telemetry host disk collector stopped", slog.String("error", err.Error()))
		}
	})

	memoryCollector := telemetry.NewHostMemoryCollector(hostResourceID, telemetryDB, metricsCollectionInterval, logger)
	safego.Go("host memory collector", func() {
		if err := memoryCollector.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("telemetry host memory collector stopped", slog.String("error", err.Error()))
		}
	})

	// OS patch counters need the mesh node row.
	if meshCfg != nil {
		patchCollector := telemetry.NewHostPatchCollector(nil, "node:"+meshCfg.localNodeID, telemetryDB, osPatchCheckInterval(), logger)
		safego.Go("host patch collector", func() {
			if err := patchCollector.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("telemetry host patch collector stopped", slog.String("error", err.Error()))
			}
		})
	}

	logCollector := telemetry.NewLogCollector(client, telemetryDB, logBroadcaster, logger)
	logCollector.SetNodeSource(&multiNodeLogSource{local: client, registry: agentRegistry})
	logCollector.SetLeakDetector(s.secretLeakDetector())
	safego.Go("log collector", func() {
		if err := logCollector.Run(ctx, logTargetsResyncInterval, logTargets(db, client, agentRegistry, meshCfg, logger)); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("telemetry log collector stopped", slog.String("error", err.Error()))
		}
	})
	safego.Go("log collector waker", func() { wakeLogCollectorOnContainerEvents(ctx, resilientEventSource{client, logger}, logCollector) })
	runLogsRetentionSweep(ctx, telemetryDB, db, retentionSetting(s.apiRouter, runtimesettings.KeyLogsRetention, profileRetention), logger)

	// A pure extra consumer of the log stream: never touches logCollector or its store writes.
	drainForwarder := telemetry.NewDrainForwarder(logBroadcaster, notifyClient, logger, b.ShortName)
	if s.apiRouter != nil {
		s.apiRouter.SetLogDrainHealth(drainForwarder)
		s.apiRouter.SetLogDrainResend(telemetry.NewDrainResender(ctx, drainForwarder, telemetryDB, drainConfigOf(db, drainResolver(s.secretsManager))))
	}
	safego.Go("log drain forwarder", func() {
		if err := drainForwarder.Run(ctx, logTargetsResyncInterval, drainTargets(db, drainResolver(s.secretsManager))); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("telemetry log drain forwarder stopped", slog.String("error", err.Error()))
		}
	})
	s.startLocalOnboarding()
}

// startVolumeSizeRetention drops volume size samples older than the saved retention.
func startVolumeSizeRetention(ctx context.Context, db *telemetry.DB, rs *runtimesettings.Service, logger *slog.Logger) {
	footprint.After(ctx, logsRetentionSweepInterval, logsRetentionSweepInterval, func(ctx context.Context) {
		keep := rs.Duration(ctx, runtimesettings.KeyVolumesSizeHistoryRetention)
		if keep <= 0 {
			return
		}
		err := db.PruneMetrics(ctx, time.Now().Add(-keep),
			alerting.MetricVolumeUsedBytes, alerting.MetricVolumeTotalBytes, alerting.MetricVolumeFreeBytes)
		if err != nil && ctx.Err() == nil {
			logger.Warn("volume size history prune failed", slog.String("error", err.Error()))
		}
	})
}

// startAlerting starts the alerting engine and its sweepers.
func (s *bootState) startAlerting() {
	ctx, logger := s.ctx, s.logger
	agentDataDir := s.agentDataDir
	agentRegistry := s.agentRegistry
	alertingDB := s.alertingDB
	apiRouter := s.apiRouter
	b := s.b
	client := s.client
	cpDR := s.cpDR
	db := s.db
	deployDispatcher := s.deployDispatcher
	emailSender := s.emailSender
	engine := s.engine
	gate := s.gate
	meshCfg := s.meshCfg
	notifyClient := s.notifyClient
	pluginMgr := s.pluginMgr.Load()
	pushSender := s.pushSender
	telemetryDB := s.telemetryDB
	// WithRecorder also persists restarts as a container_restart_count sample for the metrics dashboard.
	restartTracker := alerting.NewRestartTracker().WithRecorder(telemetryDB, logger).
		WithHistory(newRestartHistory(db, apiRouter.RuntimeSettings), logger)
	stopRecorder := newStopRecorder(db, client, apiRouter.RuntimeSettings, logger)
	restartTracker.WithStops(stopRecorder)
	restartTracker.WatchFrom(time.Now())
	s.crashBackoff(logger).SetIdleObserver(restartTracker.Forget)
	apiRouter.SetRestartCounter(restartTracker)
	safego.Go("restart tracker", func() {
		if err := restartTracker.Run(ctx, resilientEventSource{client, logger}, db, restartTrackerResyncInterval, logger); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("alerting restart tracker stopped", slog.String("error", err.Error()))
		}
	})

	alertingFederator := telemetry.NewLocalFederator(telemetryDB)
	alerting.SetSampleLookbackSource(func() time.Duration {
		c, rs := context.Background(), apiRouter.RuntimeSettings()
		return telemetry.CumulativeLookback(max(metricsIdleInterval, rs.Duration(c, runtimesettings.KeyMetricsIdleInterval)),
			rs.Duration(c, runtimesettings.KeyMetricsSampleInterval))
	})
	alerting.SetNotifyRetryAfterMaxSource(func() time.Duration {
		return apiRouter.RuntimeSettings().Duration(context.Background(), runtimesettings.KeyAlertsNotifyRetryAfterMax)
	})
	pluginSender := pluginSenderFor(pluginMgr)
	alertingNewNotifier := func(r alerting.Rule) alerting.Notifier {
		return alerting.NewNotifierWithPlugins(notifyClient, alerting.TemplatedSender{Sender: emailSender, Render: alertMailRenderer(db, *b)}, pushSender, pluginSender, r)
	}
	// db and apiRouter satisfy the alerting source interfaces structurally, so no adapters are needed.
	tlsSuppress := alerting.CertSuppressor(func(c context.Context) func(string) bool {
		return tlsowner.Load(c, db, db, nil).Suppressed
	})
	alertingEngine := alerting.NewEngine(alertingDB, alertingFederator, alertingFederator, restartTracker, alerting.NewSuppressedCertSource(db, tlsSuppress), db,
		certExpiryWarningWindow(logger), certRenewalStalledThreshold(logger), db, patchStatusThreshold(logger), nodeDiskSpaceThreshold(logger),
		db, nodeCPUThreshold(logger), nodeMemoryThreshold(logger), db, apiRouter, domainHealthCheckInterval(logger),
		db, backupMissingGracePeriod(logger), alertingNewNotifier, logger)
	alertingEngine.SetQueues(apiRouter)
	appHealth := alerting.NewAppHealthTracker()
	alertingEngine.SetAppHealth(alerting.WithCauses(alerting.WithFailedWakes(appHealth, db), func(c context.Context, service string) ([]reconcile.Condition, error) {
		return db.GetConditions(c, application.ControllerName(service))
	}, diagnose.AlertCause))
	canary.SetDefaultSignals(alerting.NewCanarySignals(appHealth, alertingDB))
	apiRouter.SetProbeHistory(s.liveness())
	s.liveness().SetObserver(func(container, service string, unhealthy bool, failures int, at time.Time) {
		appHealth.Record(container, service, unhealthy, failures, at)
		stopRecorder.NoteHealth(container, unhealthy, at)
	})
	if s.pipelineEngine != nil {
		// Off the alert tick, so a slow pipeline start never delays alerting.
		alertingEngine.SetOnFiring(alerting.OffTick(ctx, defaultPipelineAlertQueue,
			func(c context.Context) time.Duration {
				return apiRouter.RuntimeSettings().Duration(c, runtimesettings.KeyPipelineAlertTimeout)
			}, startPipelinesOnAlert(db, s.pipelineEngine, logger), logger))
	}
	alertingEngine.SetRuleActions(apiRouter, apiRouter.RuleActionsEnabled, apiRouter.RuleActionCooldown)
	alertingEngine.SetAdvisoryWatch(apiRouter,
		func(c context.Context) bool {
			return apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyAlertsAdvisoryNotify)
		},
		func(c context.Context) string {
			return apiRouter.RuntimeSettings().String(c, runtimesettings.KeyAlertsAdvisoryMinSeverity)
		})
	startEgressDenialCollector(ctx, client, db, apiRouter, logger)
	if s.supplyChainSvc != nil {
		alertingEngine.SetVulnWatch(vulnWatchSource{svc: s.supplyChainSvc})
	}
	alertingEngine.SetLogArchive(objectstore.HealthSource{Store: db})
	alertingEngine.SetJobFailing(db, scheduledtask.FailureAlertWindow, scheduledtask.FailureAlertBatch)
	alertingEngine.SetExportHealth(exportHealthSource{db: db})
	alertingEngine.SetReconcilerLag(reconcilerLagAlertSource{lag: engine.Lag, warn: func(c context.Context) time.Duration {
		return time.Duration(apiRouter.RuntimeSettings().Int(c, runtimesettings.KeyReconcileLagWarnSeconds)) * time.Second
	}})
	auditWatch := &auditChainWatcher{db: db, logger: logger, interval: func(c context.Context) time.Duration {
		return time.Duration(apiRouter.RuntimeSettings().Int(c, runtimesettings.KeyAuditVerifyIntervalMinutes)) * time.Minute
	}}
	alertingEngine.SetAuditChain(auditWatch)
	auditWatch.run(ctx)
	alertingEngine.SetBackupCopy(backupCopyAlertSource{db: db}, backup.CopyLagAlertFromEnv(os.LookupEnv))
	alertingEngine.SetBackupSizeAnomaly(backupSizeAlertSource{db: db}, func(c context.Context) alerting.BackupSizePolicy {
		live := apiRouter.RuntimeSettings()
		return alerting.BackupSizePolicy{
			Percent:  live.Int(c, runtimesettings.KeyBackupSizeAnomalyPercent),
			Baseline: live.Int(c, runtimesettings.KeyBackupSizeAnomalyBaseline),
		}
	})
	wireReplicaAndDurationAlerts(alertingEngine, db, apiRouter.RuntimeSettings())
	alertingEngine.SetBackupUnprotected(apiRouter, func(c context.Context) alerting.UnprotectedBackupPolicy {
		return alerting.UnprotectedBackupPolicy{IncludeNeverRan: apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeyBackupUnprotectedIncludeNeverRan)}
	})
	alertingEngine.SetDurationRegression(durationAlertSource{db: db}, func(c context.Context) alerting.DurationRegressionPolicy {
		live := apiRouter.RuntimeSettings()
		return alerting.DurationRegressionPolicy{
			Percent:  live.Int(c, runtimesettings.KeyAlertsDurationRegressionPercent),
			Recent:   live.Int(c, runtimesettings.KeyAlertsDurationRegressionRecent),
			Baseline: live.Int(c, runtimesettings.KeyAlertsDurationRegressionBaseline),
		}
	})
	alertingEngine.SetRegistryRefresh(registryRefreshSource{db: db})
	alertingEngine.SetDNSCredentials(apiRouter)
	alertingEngine.SetSecretRefs(apiRouter)
	alertingEngine.SetSecretExpiry(apiRouter)
	alertingEngine.SetCertWrites(certWriteSource{health: ingressdriver.DefaultCertWriteHealth()})
	alertingEngine.SetNodeCertThresholds(nodeCertThresholds())
	alertingEngine.SetTrafficSources(db, alerting.NewSuppressedACMESource(ingressdriver.DefaultACMEFailures(), tlsSuppress))
	alertingEngine.SetRegistrationExpiry(dnszones.NewRDAP(netguard.NewClient(), dnszones.RDAPOptionsFromEnv()))
	certPolicy := alerting.CertPolicyFromEnv(os.Getenv)
	certPolicy.BaseURL = dashboardBaseURL()
	alertingEngine.SetCertExpiryPolicy(certPolicy)
	alertingEngine.SetVersionSkew(db, upgrade.DefaultFetchers(b.RepoSlug()))
	alertingEngine.SetBudgets(apiRouter)
	alertingEngine.SetCostAnomaly(apiRouter)
	alertingEngine.SetLogRulePolicySource(func() alerting.LogRulePolicy {
		l := apiRouter.RuntimeSettings().LogRuleLimits(context.Background())
		return alerting.LogRulePolicy{EvalEvery: l.EvalEvery, MaxWindow: l.MaxWindow, MaxRows: l.MaxRows, Samples: l.Samples}
	})
	alertingEngine.SetLogScope(apiRouter)
	alertingEngine.SetNodeThresholds(func() alerting.NodeThresholdPolicy {
		c, rs := context.Background(), apiRouter.RuntimeSettings()
		return alerting.NodeThresholdPolicy{
			CPUPercent: float64(rs.Int(c, runtimesettings.KeyNodeCPUThresholdPercent)), MemoryPercent: float64(rs.Int(c, runtimesettings.KeyNodeMemoryThresholdPercent)),
			DiskPercent: float64(rs.Int(c, runtimesettings.KeyNodeDiskThresholdPercent)), SustainedIntervals: rs.Int(c, runtimesettings.KeyNodeThresholdSustained),
		}
	}, db)
	alertingEngine.SetDomainTraffic(apiRouter)
	alertingEngine.SetDomainOwners(db, alertingDB)
	alertingEngine.SetDatabaseOwners(db, alertingDB)
	alertingEngine.SetOnAutoDisabled(auditRuleAutoDisabled(db, logger))
	alertingEngine.SetCPUAlerts(cpuAlertPolicy(apiRouter.RuntimeSettings))
	alertingEngine.SetLogHazards(apiRouter.HostLogHazards)
	docker.SetLogReadLimits(liveLogReadLimits(apiRouter.RuntimeSettings))
	setHelperRemoveTimeout(apiRouter.RuntimeSettings)
	alertingEngine.SetLocalCPUNode(meshLocalNodeID(meshCfg))
	// Slightly under the interval, so each sampler pass gets a fresh report and other readers share it.
	client.SetVolumeSizeTTL(func() time.Duration {
		return apiRouter.RuntimeSettings().Duration(context.Background(), runtimesettings.KeyVolumesUsageSampleInterval) * 9 / 10
	})
	keepLegacyVolumePercent(logger)
	wireVolumeUsage(ctx, alertingEngine,
		volumeNodes{local: client, localNodeID: meshLocalNodeID(meshCfg), registry: agentRegistry, remoteDisk: apiRouter.NodeDiskBytes},
		db, telemetryDB, func() alerting.VolumePolicy { return apiRouter.VolumeUsagePolicy(context.Background()) }, logger)
	alertingEngine.SetEmailDelivery(db)
	alertingEngine.SetCleanup(apiRouter)
	alertingEngine.SetUPSPower(apiRouter)
	alertingEngine.SetMeshLinks(apiRouter, func(c context.Context) time.Duration {
		return apiRouter.RuntimeSettings().Duration(c, runtimesettings.KeyAlertsMeshLinkHold)
	})
	alertingEngine.SetQueryWatches(apiRouter)
	alertingEngine.SetDatabaseHealth(apiRouter)
	alertingEngine.SetDatabaseAlerts(apiRouter, apiRouter.DatabaseAlertPolicy)
	alertingEngine.SetPreviewScope(previewAlertScope(db, apiRouter.RuntimeSettings()))
	if src := s.deployDispatcher.Outcomes(); src != nil {
		alertingEngine.SetDeployFailures(src)
	}
	routeDefaultAlerts(ctx, logger, alertingDB, db, emailSender)
	if live := apiRouter.RuntimeSettings(); live != nil {
		alertingEngine.SetDefaultAlerts(db, func(c context.Context) bool { return live.Bool(c, runtimesettings.KeyAlertsDefaultsEnabled) },
			func(c context.Context) alerting.DefaultThresholds {
				return alerting.DefaultThresholds{
					CrashloopRestarts: live.Int(c, runtimesettings.KeyAlertsDefaultCrashLoop),
					ErrorRatePercent:  float64(live.Int(c, runtimesettings.KeyAlertsDefault5xxPercent)),
					MinRequests:       float64(live.Int(c, runtimesettings.KeyAlertsDefault5xxMinReqs)),
				}
			})
		alertingEngine.SetRenotify(func(c context.Context) time.Duration {
			return time.Duration(live.Int(c, runtimesettings.KeyAlertsRenotifyInterval)) * time.Hour
		}, alertingDB)
		runOnCallEscalation(ctx, logger, oncall.StoreAdapter{DB: db}, alertingDB, alertingEngine, func(c context.Context) time.Duration {
			return time.Duration(live.Int(c, runtimesettings.KeyOnCallCheckInterval)) * time.Second
		})
	}
	wireWeeklyDigest(ctx, logger, apiRouter, alertingDB, db, alertingFederator, restartTracker, emailSender, apiRouter.RuntimeSettings())
	s.startAttentionWarnings()
	safego.Go("registry credential refresh", func() {
		if err := apiRouter.RunRegistryRefresher(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("registry credential refresh stopped", slog.String("error", err.Error()))
		}
	})
	runUsageRollup(ctx, apiRouter)
	rs := apiRouter.RuntimeSettings()
	if rs != nil {
		db.SetTouchFlushInterval(rs.Duration(ctx, runtimesettings.KeyStoreTouchFlush))
	}
	wireImageMirror(rs, db, s.secretsManager, logger)
	runLiveSettings(ctx, rs, logger)
	safego.Go("upload spool sweep", func() {
		if err := api.RunSpoolSweeper(ctx, logger); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("upload spool sweep stopped", slog.String("error", err.Error()))
		}
	})
	safego.Go("memory trim", func() {
		footprint.RunTrim(ctx, logger, os.Getenv, &footprint.LiveSettings{
			GCPercent:       func(c context.Context) int { return rs.Limit(c, runtimesettings.KeyFootprintGCPercent) },
			MemLimitPercent: func(c context.Context) int { return rs.Limit(c, runtimesettings.KeyFootprintMemLimitPercent) },
			MemLimitMB:      func(c context.Context) int { return rs.Limit(c, runtimesettings.KeyFootprintMemLimitMB) },
			TrimInterval:    func(c context.Context) time.Duration { return rs.Duration(c, runtimesettings.KeyFootprintTrimInterval) },
			TrimMinIdleMB:   func(c context.Context) int { return rs.Limit(c, runtimesettings.KeyFootprintTrimMinIdleMB) },
		})
	})
	footprint.Schedule(ctx, "database teardown retry", time.Minute, logger, apiRouter.RetryDatabaseTeardowns)
	footprint.Schedule(ctx, "email delivery log prune", time.Hour, logger, func(c context.Context) error {
		_, err := pruneEmailDeliveries(c, db, emailLogRetention(c, apiRouter.RuntimeSettings()), time.Now())
		return err
	})
	runSpendCaps(ctx, apiRouter)
	runCostBudgets(ctx, apiRouter)
	runAutoscaler(ctx, apiRouter, autoscale.IntervalFromEnv(autoscale.OSEnv))
	alertingEngine.SetChanges(withLogSignatures(changes.New(db, db, db, logger), alertingFederator), alertDashboardLink())
	alertingEngine.SetAppContext(db)
	alertingEngine.SetActionLinks(s.actionLinks)
	noiseControl := alerting.NewNoiseControl(alertNoiseConfig(logger, apiRouter.RuntimeSettings()), alertingDB, db, logger)
	if runner := wireAnalysisHook(noiseControl, db, alertingFederator, alertingDB, logger); runner != nil {
		apiRouter.SetAnalysisRunner(runner)
	}
	alertingEngine.SetNoiseControl(noiseControl)
	alertingEngine.SetAlertRouting(db, alertingDB)
	safego.Go("status page sampler", func() {
		if err := apiRouter.RunStatusPageSampler(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("status page sampler stopped", slog.String("error", err.Error()))
		}
	})
	safego.Go("bucket webhook delivery", func() {
		if err := apiRouter.RunBucketWebhooks(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("bucket webhook delivery stopped", slog.String("error", err.Error()))
		}
	})
	// Always wired: cp_backup.interval is live, so scheduling can be turned on later.
	alertingEngine.SetControlPlaneBackups(cpbackup.AlertSource{Local: cpbackup.NewManager(db, agentDataDir), Svc: cpDR, Scheduled: func() bool {
		return apiRouter.RuntimeSettings().Duration(context.Background(), runtimesettings.KeyCPBackupInterval) > 0
	}}, 0)
	// Opt-in per app (AutoRollbackOnCrashloop, off by default), so wiring it unconditionally is safe.
	alertingEngine.SetAutoRollback(db, engine)
	// Opt-in per app (AutoRollbackOnSLOBurn, off by default), like the crashloop rollback.
	alertingEngine.SetSLOBurnAutoRollback(db, engine, alertingDB)
	startDeployWatch(ctx, gate, deployWatchDeps{db: db, local: client, registry: agentRegistry, localNodeID: meshLocalNodeID(meshCfg),
		restarts: restartTracker, metrics: alertingFederator, sampleEvery: metricsCollectionInterval, nudger: engine, dispatcher: deployDispatcher, logger: logger, paths: newMeshPathResolver(meshCfg, db),
		windows: func(c context.Context) deploysafety.Windows { return deployWindowsFrom(c, apiRouter.RuntimeSettings()) }})
	alertingDone := make(chan struct{})
	safego.Go("alerting engine", func() {
		defer close(alertingDone)
		if err := alertingEngine.Run(ctx, alertEvaluationInterval); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("alerting engine stopped", slog.String("error", err.Error()))
		}
	})
	// Registered after the stores open, so it runs before they close.
	s.later(func() {
		select {
		case <-alertingDone:
		case <-time.After(httpShutdownTimeout):
			logger.Warn("alerting engine did not stop before the stores closed")
		}
	})
	s.alertingEngine = alertingEngine
	s.startAlertIncidents()
}

// startSchedulers starts the backup, task, sleep and housekeeping schedulers.
func (s *bootState) startSchedulers() {
	ctx, logger := s.ctx, s.logger
	agentDataDir := s.agentDataDir
	agentRegistry := s.agentRegistry
	alertingDB := s.alertingDB
	alertingEngine := s.alertingEngine
	apiRouter := s.apiRouter
	b := s.b
	backupRunner := s.backupRunner
	backupVerifyRunner := s.backupVerifyRunner
	client := s.client
	db := s.db
	deployDispatcher := s.deployDispatcher
	engine := s.engine
	meshCfg := s.meshCfg
	scheduledTaskRunner := s.scheduledTaskRunner
	secretsManager := s.secretsManager
	creds := backupCreds(db, secretsManager)
	telemetryDB := s.telemetryDB
	rtSettings := apiRouter.RuntimeSettings()
	// Gated on backupRunner: a scheduled backup needs the same master-key-backed credentials as a manual one.
	if backupRunner != nil {
		safego.Go("owed backup post hooks", func() { backupRunner.RunOwedPostHooks(ctx) })
		startBackupTargetProbe(ctx, logger, apiRouter, db, &backup.TargetTester{Store: db, Secrets: creds, Tester: routedStorage(agentRegistry)})
		scheduler := backup.NewScheduler(db, backupRunner, routedStorage(agentRegistry), logger)
		// Every scheduled backup is auto-verified right after it
		// completes, no opt-in toggle: same "just works" default the
		// manual verify button already gives an operator on demand.
		scheduler.Verifier = backupVerifyRunner
		scheduler.Policies, scheduler.GFS = db, db
		scheduler.Tombstones = db
		attachVolumeProtection(scheduler, s.apiRouter, db, backupRunner, logger)
		scheduler.DefaultRetentionHours = func(ctx context.Context) int {
			return s.apiRouter.RuntimeSettings().Int(ctx, runtimesettings.KeyBackupDefaultRetentionHours)
		}
		scheduler.DefaultLocalKeep = func(ctx context.Context) int {
			return s.apiRouter.RuntimeSettings().Int(ctx, runtimesettings.KeyBackupLocalKeep)
		}
		backup.SetLocalMinFreeSource(func() int {
			return s.apiRouter.RuntimeSettings().Int(context.Background(), runtimesettings.KeyBackupLocalMinFreeMB)
		})
		scheduler.CatchUpMinGap = func(ctx context.Context) time.Duration {
			return time.Duration(s.apiRouter.RuntimeSettings().Int(ctx, runtimesettings.KeyBackupCatchUpMinGap)) * time.Hour
		}
		scheduler.RunWindow = func(ctx context.Context) string {
			return s.apiRouter.RuntimeSettings().String(ctx, runtimesettings.KeyBackupRunWindow)
		}
		backup.SetUploadLimit(func() int {
			return s.apiRouter.RuntimeSettings().Int(context.Background(), runtimesettings.KeyBackupUploadKBPerSec)
		})
		scheduler.ComposeServices = newComposeServiceBackupRunner(db, client, agentRegistry, backupRunner)
		scheduler.BaseBackups = newBaseBackupRunner(db, creds, databaseRuntime(db, client, agentRegistry), backupRunner, logger)
		walShip := newWALShipScheduler(db, databaseRuntime(db, client, agentRegistry), backupRunner, logger)
		apiRouter.SetWALShipStatus(walShip)
		startWhenWork(ctx, logger, "backups", hasScheduledBackups(db), func() {
			startBackupDrills(ctx, logger, db, newBackupProtection(db, creds, client, routedStorage(agentRegistry), backupRunner, logger), alertingEngine)
			startBackupCopies(ctx, logger, db, creds, routedStorage(agentRegistry))
			startSqliteCopies(ctx, logger, &backup.SqliteContinuous{
				Store: db, Runner: backupRunner, Local: client,
				Deleter: routedStorage(agentRegistry), Tombstones: db, Logger: logger,
				Settings: func(ctx context.Context) runtimesettings.BackupContinuous {
					return s.apiRouter.RuntimeSettings().BackupContinuous(ctx)
				},
			}, db)
			safego.Go("backup scheduler", func() {
				if err := scheduler.Run(ctx, backupSchedulerInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
					logger.Error("backup scheduler stopped", slog.String("error", err.Error()))
				}
			})
			safego.Go("wal ship scheduler", func() {
				if err := walShip.Run(ctx, walShipInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
					logger.Error("wal ship scheduler stopped", slog.String("error", err.Error()))
				}
			})
		})
	}

	// Always runs: scheduledTaskRunner needs no master key, so this loop is never gated.
	localNodeID := ""
	if meshCfg != nil {
		localNodeID = meshCfg.localNodeID
	}
	scheduledTaskRunner.HTTPConfigs = db
	scheduledTaskRunner.Shutdown = ctx
	scheduledTaskRunner.Target = jobHTTPTarget{
		db: db, nudger: engine, local: client,
		nodes: lbNodeUpstreams{db: db, local: client, registry: agentRegistry, localNodeID: localNodeID},
	}
	s.functionQueue.Target = scheduledTaskRunner.Target
	go webhookinbox.RunPruner(ctx, db, runtimesettings.New(db, os.LookupEnv), logger)
	queueDone := make(chan struct{})
	safego.Go("function queue", func() {
		defer close(queueDone)
		if err := s.functionQueue.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("function queue stopped", slog.String("error", err.Error()))
		}
	})
	// Calls in flight record their result before the stores close.
	s.later(func() {
		select {
		case <-queueDone:
		case <-time.After(httpShutdownTimeout):
			logger.Warn("function queue did not stop before the stores closed")
		}
	})
	// One cheap pass over stored schedules saved before save time validation.
	schedulescan.LogWarnings(ctx, db, logger, time.Now())
	apiRouter.SetScheduleScan(db)
	// An invalid monitor config already stops startMonitors.
	if monitorCfg, err := monitor.ConfigFromEnv(os.LookupEnv); err == nil {
		safego.Go("monitor auto watch", func() { apiRouter.RunMonitorAutoWatch(ctx, monitorCfg.FlushInterval, db) })
	}
	scheduledTaskScheduler := scheduledtask.NewScheduler(db, scheduledTaskRunner, logger)
	scheduledTaskScheduler.Lookback = scheduledTaskRunner.Limits.CatchUpLookback
	safego.Go("scheduled task scheduler", func() {
		if err := scheduledTaskScheduler.Run(ctx, scheduledTaskSchedulerInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("scheduled task scheduler stopped", slog.String("error", err.Error()))
		}
	})

	// Fires through the same git-source deploy path a webhook push uses.
	appScheduleScheduler := scheduledeploy.NewScheduler(db, db, apiRouter, logger)
	appScheduleScheduler.OneShotCatchUp = appScheduleOneShotCatchUp(logger)
	startWhenUsed(ctx, logger, "scheduled deploys", anyRows(db.ListEnabledAppSchedules), func() {
		safego.Go("scheduled deploy scheduler", func() {
			if err := appScheduleScheduler.Run(ctx, appScheduleSchedulerInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("scheduled deploy scheduler stopped", slog.String("error", err.Error()))
			}
		})
	})

	rebuilder := &scheduledeploy.Rebuilder{Store: db, Freeze: db, Trigger: apiRouter, Logger: logger}
	startWhenUsed(ctx, logger, "scheduled rebuilds", anyRows(db.ListAppRebuildSchedules), func() {
		safego.Go("scheduled rebuild runner", func() {
			if err := rebuilder.Run(ctx, appScheduleSchedulerInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("scheduled rebuild runner stopped", slog.String("error", err.Error()))
			}
		})
	})

	oneShotRunner := &scheduledeploy.OneShotRunner{
		Store: db, Freeze: db, Exec: apiRouter, Notify: apiRouter, Logger: logger,
		Grace: scheduledDeployGrace(logger), StaleRun: scheduledDeployStaleRun(logger),
	}
	conditionalWatcher := &scheduledeploy.ConditionalWatcher{Store: db, Check: apiRouter, Notify: apiRouter, Logger: logger}
	startWhenUsed(ctx, logger, "one-shot deploys", func(c context.Context) (bool, error) {
		rows, err := db.ListScheduledDeploys(c, "", nil, 1)
		return len(rows) > 0, err
	}, func() {
		safego.Go("conditional promotion watcher", func() {
			if err := conditionalWatcher.Run(ctx, appScheduleSchedulerInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("conditional promotion watcher stopped", slog.String("error", err.Error()))
			}
		})
		safego.Go("one-shot deploy runner", func() {
			if err := oneShotRunner.Run(ctx, appScheduleSchedulerInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("one-shot scheduled deploy runner stopped", slog.String("error", err.Error()))
			}
		})
	})

	sleepCfg := appsleep.ConfigFromEnv(os.Getenv)
	portWake := &appsleep.PortWakeManager{
		Store: db, Apps: db, Nudger: engine, Events: db, Logger: logger, Cfg: sleepCfg, Ready: apiRouter.AppReadyAfter,
		IsLocal: func(nodeID string) bool { return nodeID == "" || (meshCfg != nil && nodeID == meshCfg.localNodeID) },
	}
	appSleepScheduler := &appsleep.Scheduler{
		Sleep: db, Apps: db, Traffic: telemetryDB, Nudger: engine, Events: db, Logger: logger, Cfg: sleepCfg,
		Metrics: telemetryDB, Breakdowns: telemetryDB, Conns: portWake, Ops: db, Fleet: db, PortWake: portWake, PortSync: portWake,
		Judge: core.JudgeSleep, Stats: db,
		UsageWindow: func(c context.Context) time.Duration {
			return time.Duration(apiRouter.RuntimeSettings().Limit(c, runtimesettings.KeyAppSleepUsageWindowMinutes)) * time.Minute
		},
	}
	if keptOff, err := db.SleepStackKeptOff(ctx); err != nil || keptOff {
		// A read failure also keeps per service sleep: it never stops more than before.
		if err != nil {
			logger.Warn("app sleep: read stack default failed", slog.String("error", err.Error()))
		}
		if err := apiRouter.RuntimeSettings().SetDefault(runtimesettings.KeySleepStack, "false"); err != nil {
			logger.Warn("app sleep: keep per service default failed", slog.String("error", err.Error()))
		}
	}
	appsleep.SetStackSource(func(c context.Context) bool {
		return apiRouter.RuntimeSettings().Bool(c, runtimesettings.KeySleepStack)
	})
	appsleep.SetRouteWaitSource(func(c context.Context) time.Duration {
		return apiRouter.RuntimeSettings().Duration(c, runtimesettings.KeyAppSleepRouteWait)
	})
	appsleep.SetStartHoldSource(apiRouter.SavedChangesHold)
	apiRouter.SetSleepRuntime(portWake, appSleepScheduler)
	go apiRouter.RunWakeAhead(ctx)
	apiRouter.SetNapReclaimCheck(napmem.CgroupFS{}.Unavailable)
	safego.Go("app sleep port wake", func() {
		if err := portWake.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("app sleep port wake stopped", slog.String("error", err.Error()))
		}
	})
	safego.Go("app sleep scheduler", func() {
		if err := appSleepScheduler.Run(ctx, appsleep.DefaultInterval); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("app sleep scheduler stopped", slog.String("error", err.Error()))
		}
	})

	deployURLSyncer := &deployurls.Syncer{
		Store: db, Config: deployurls.FromProcessEnv(), Mode: storedDeployURLMode(db), HostFor: apiRouter.DeployURLHost,
		Remove: apiRouter.RemoveDeployURLService, Nudge: apiRouter.NudgeReconcilers, Logger: logger,
	}
	safego.Go("deploy url syncer", func() {
		if err := deployURLSyncer.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("deploy url syncer stopped", slog.String("error", err.Error()))
		}
	})

	dbAccessSweeper := &dbaccess.Sweeper{Store: dbaccess.StoreAdapter{DB: db}, Revoker: apiRouter, Auditor: apiRouter, Logger: logger}
	footprint.ScheduleNow(ctx, "database access sweep", dbaccess.SweepIntervalFromEnv(os.Getenv), nil, func(c context.Context) error {
		dbAccessSweeper.Sweep(c)
		apiRouter.RestoreRedisUsers(c)
		return nil
	})

	secretSweep, secretSweepAge := docker.SecretSweepFromEnv(os.Getenv)
	footprint.ScheduleNow(ctx, "secret directory sweep", secretSweep, logger, func(c context.Context) error {
		return client.SweepSecretDirs(c, secretSweepAge)
	})

	digestRunner := &alerting.DigestRunner{DB: alertingDB, Sender: deployDispatcher, CanSee: apiRouter.InboxVisibilityFor, Logger: logger, DashboardURL: previewURL(db)}
	footprint.Schedule(ctx, "inbox digest", 10*time.Minute, logger, func(c context.Context) error {
		_, err := digestRunner.RunOnce(c)
		return err
	})

	inboxTidy := &alerting.TidyRunner{DB: alertingDB, Cfg: alerting.TidyConfigFromEnv(os.Getenv), Logger: logger}
	footprint.Schedule(ctx, "inbox tidy", inboxTidy.Cfg.Interval, logger, func(c context.Context) error {
		res, err := inboxTidy.RunOnce(c)
		if err == nil && res.Archived+res.Pruned > 0 {
			logger.Info("alerting: inbox tidied", slog.Int("archived", res.Archived), slog.Int("pruned", res.Pruned))
		}
		return err
	})

	startSecretRotation(ctx, logger, db, apiRouter, secretsManager != nil)

	startDatabaseUpgrades(ctx, logger, db, creds, client, agentRegistry, routedStorage(agentRegistry), engine.Nudge, backupRunner, backupVerifyRunner, alertingDB, deployDispatcher,
		func(nodeID string) bool { return nodeID == "" || (meshCfg != nil && nodeID == meshCfg.localNodeID) }, apiRouter)

	startOfflineDrive(ctx, logger, agentDataDir, db, &backup.DownloadRunner{Store: db, Secrets: creds, Downloader: routedStorage(agentRegistry)},
		rtSettings, channelNotice(alertingDB, deployDispatcher))

	startWhenUsed(ctx, logger, "database password rotation", anyRows(db.ListDesiredDatabases), func() {
		safego.Go("database password rotation", func() {
			if err := apiRouter.RunDatabasePasswordRotation(ctx, databasePasswordRotationInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("database password rotation stopped", slog.String("error", err.Error()))
			}
		})
	})

	imageUpdateScheduler := &imageupdate.Scheduler{Store: db, Checker: apiRouter, Logger: logger}
	footprint.Schedule(ctx, "image update check", imageupdate.IntervalFromEnv(logger), logger, imageUpdateScheduler.Tick)
	stackUpdateScheduler := &imageupdate.StackScheduler{Store: db, Applier: apiRouter, Logger: logger}
	footprint.Schedule(ctx, "stack image update check", imageupdate.IntervalFromEnv(logger), logger, stackUpdateScheduler.Tick)

	apiRouter.RecoverComposeMoves(ctx)
	apiRouter.StartAdvisorAutoApply(ctx)
	apiRouter.StartFixitStanding(ctx)

	safego.Go("cert watchdog", func() { apiRouter.RunCertWatchdog(ctx) })

	// Only checks when an operator has opted into auto_update_enabled.
	startUpgradeScheduler(ctx, logger, apiRouter)
	updateCheckScheduler := updatecheck.NewScheduler(db, logger, b.RepoSlug())
	if m := apiRouter.Announcements(); m != nil {
		updateCheckScheduler.Announcements = m
	}
	updateCheckScheduler.Releases = apiRouter.ReleaseNotice(alertingDB)
	apiRouter.RunOutageNotices(ctx, alertingDB)
	footprint.Schedule(ctx, "updatecheck", updateCheckInterval(logger), logger, updateCheckScheduler.Tick)

	pinger := &installping.Reporter{DataDir: agentDataDir, Logger: logger, Config: installPingConfig(apiRouter.RuntimeSettings())}
	footprint.ScheduleNow(ctx, "install ping", 24*time.Hour, logger, pinger.Tick)

	cpBackups := cpbackup.NewManager(db, agentDataDir)
	safego.Go("control plane backups", func() {
		cpBackups.RunLive(ctx, func(c context.Context) cpbackup.Tuning {
			rs := apiRouter.RuntimeSettings()
			return cpbackup.Tuning{
				Interval:        rs.Duration(c, runtimesettings.KeyCPBackupInterval),
				Retain:          rs.Int(c, runtimesettings.KeyCPBackupRetain),
				MinFreeBytes:    int64(rs.Int(c, runtimesettings.KeyCPBackupMinFreeMB)) << 20,
				AutomaticRetain: rs.Int(c, runtimesettings.KeyCPBackupAutomaticRetain),
				Protected:       func() ([]string, error) { return referencedSnapshots(agentDataDir) },
			}
		}, logger)
	})

	// Fallback for a PR-closed webhook that never arrived; needs no master key.
	safego.Go("orphan preview sweep", func() { sweepOrphanPreviewsOnce(ctx, logger, apiRouter) })
	runStaticOrphanSweep(ctx, logger, apiRouter)
	safego.Go("network opening sweeper", func() {
		if err := apiRouter.RunLANOpenSweeper(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("network opening sweeper stopped", slog.String("error", err.Error()))
		}
	})
	apiRouter.RunProjectRestoreScheduler(ctx)
	apiRouter.RunDeployQuerySampler(ctx)
	apiRouter.RunDeployCheckSampler(ctx)
	apiRouter.RunQueueHistorySampler(ctx)
	apiRouter.RunProjectDrillScheduler(ctx)
	apiRouter.RunMailBackupScheduler(ctx)
	apiRouter.StartPreviewSweeper(ctx, previewSweepInterval(logger))
	apiRouter.StartCloudflareSync(ctx)
	startLANDNS(ctx, logger, apiRouter)
	startLANNames(ctx, logger, apiRouter)
	apiRouter.StartCertRenewalWatch(ctx)
	apiRouter.StartCloudTokenWatch(ctx)
	apiRouter.StartCloudflareProtectRevert(ctx)
	safego.Go("restart scheduler", func() {
		if err := apiRouter.RunAppRestartScheduler(ctx, api.RestartScheduleTick()); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("restart scheduler stopped", slog.String("error", err.Error()))
		}
	})

	// Enforces the operator's audit retention window so audit_log does not grow forever.
	apiRouter.RunAuditLogSweeper(ctx, auditLogSweepInterval(logger))

	// Ends time-boxed role grants for users who send no request.
	safego.Go("role grant sweeper", func() {
		if err := apiRouter.RunRoleGrantSweeper(ctx, time.Minute); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("role grant sweeper stopped", slog.String("error", err.Error()))
		}
	})

	safego.Go("vitals worker", func() { _ = apiRouter.RunVitalsWorker(ctx) }) // flushes buffered web vitals counters and prunes old rows

	// Scrapes apps that configured their own metrics endpoint; idle when none did.
	apiRouter.RunAppMetricsScraper(ctx)

	// Follows new domains until DNS and the certificate are ready; the set is persisted so a restart resumes it.
	safego.Go("dns watcher", func() {
		if err := apiRouter.RunDNSWatcher(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("dns watcher stopped", slog.String("error", err.Error()))
		}
	})

	// Asks registries whether running outside images still exist; idle when images.upstream_check_interval is 0.
	apiRouter.RunImageUpstreamChecker(ctx)

	// Certificate Transparency look-ups for managed domains; idle until ct_watch.enabled is on.
	startWhenUsed(ctx, logger, "ct watch", settingOn(rtSettings, runtimesettings.KeyCTWatchEnabled), func() {
		safego.Go("ct watch", func() {
			if err := apiRouter.RunCTWatch(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("ct watch stopped", slog.String("error", err.Error()))
			}
		})
	})

	anchorSigner := loadAnchorSigner(ctx, logger, s.secretsManager, s.apiRouter)
	// Publishes the signed audit chain head off the box; does nothing unless APP_AUDIT_ANCHOR_* is set.
	if cfg := auditanchor.ConfigFromEnv(os.LookupEnv); cfg.Enabled() {
		pub := auditanchor.New(cfg, db, logger)
		pub.SetSigner(anchorSigner)
		safego.Go("audit anchor publisher", func() { pub.Run(ctx) })
	}
	// Webhook export of each new checkpoint; the URL is a live runtime setting and empty means off.
	anchorExp := auditanchor.NewExporter(auditanchor.ExportConfigFromEnv(os.LookupEnv), auditanchor.ConfigFromEnv(os.LookupEnv).Interval, db, apiRouter.RuntimeSettings(), logger)
	anchorExp.SetSigner(anchorSigner)
	apiRouter.SetAnchorStatus(anchorExp.Status)
	startWhenUsed(ctx, logger, "audit anchor export", settingNonEmpty(rtSettings, runtimesettings.KeyAuditAnchorWebhookURL), func() { safego.Go("audit anchor exporter", func() { anchorExp.Run(ctx) }) })
	// Dead man's switch: pings an operator URL so an external monitor pages when the control plane goes silent. Empty URL means off.
	heartbeat := selfheartbeat.New(selfheartbeat.ConfigFromEnv(os.LookupEnv), rtSettings, logger)
	startWhenUsed(ctx, logger, "self heartbeat", settingNonEmpty(rtSettings, runtimesettings.KeyAlertingSelfHeartbeatURL), func() { safego.Go("self heartbeat", func() { heartbeat.Run(ctx) }) })

	apiRouter.RunSSHGuard(ctx)

	// Moves cold audit, deploy and pipeline rows into archive bundles when the policy is on.
	safego.Go("archive sweeper", func() {
		if err := apiRouter.RunArchiveSweeper(ctx, 0); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("archive sweeper stopped", slog.String("error", err.Error()))
		}
	})

	// Signed data pack updates; does nothing unless addons.enabled and addons.auto_update_data_packs are on.
	startWhenUsed(ctx, logger, "add-on auto update", settingOn(rtSettings, runtimesettings.KeyAddonsAutoUpdate), func() {
		safego.Go("add-on auto updater", func() {
			if err := apiRouter.RunAddonsAutoUpdater(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("add-on auto updater stopped", slog.String("error", err.Error()))
			}
		})
	})

	// Device login expiry sweep (api.Router.StartDeviceLoginExpirySweeper):
	// audits each lapsed CLI login exactly once, even when no CLI polls.
	apiRouter.StartDeviceLoginExpirySweeper(ctx)

	// Same reasoning as the audit log sweep, for the only inbound-webhook history table.
	apiRouter.RunWebhookDeliverySweeper(ctx, webhookDeliverySweepInterval(logger))

	// Forgets parked domains older than domains.parked_retention_days; does nothing while that is 0.
	apiRouter.StartParkedRetentionSweeper(ctx)

	// Tears down sandboxes whose lifetime ran out.
	apiRouter.StartSandboxSweeper(ctx)
	apiRouter.StartDebugCopySweeper(ctx)
	apiRouter.StartDeployCandidateSweeper(ctx)
	safego.Go("migration rehearsal recovery", func() { apiRouter.RecoverMigrationRehearsals(ctx) })
	// Before the scheduler's first tick, so an interrupted drill does not hold the server.
	apiRouter.RecoverProjectDrills(ctx)
	safego.Go("image job recovery", func() { apiRouter.RecoverImageJobs(ctx) })
	apiRouter.RecoverReleaseGroupRuns(ctx)
	s.later(startSQLSchedules(ctx, logger, db, apiRouter))
	apiRouter.RunSchemaHistory(ctx)
	s.later(startBranchRefreshes(ctx, logger, db, apiRouter))
	startWhenUsed(ctx, logger, "release archive sources", func(c context.Context) (bool, error) {
		list, err := db.ListReleaseArchiveSources(c)
		return len(list) > 0, err
	}, func() {
		safego.Go("release archive sources", func() {
			if err := apiRouter.RunArchiveSources(ctx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("release archive sources stopped", slog.String("error", err.Error()))
			}
		})
	})
	startWhenUsed(ctx, logger, "shipped comments", func(c context.Context) (bool, error) {
		apps, err := db.ListShippedCommentApps(c)
		return len(apps) > 0, err
	}, func() {
		safego.Go("shipped comments", func() {
			if err := apiRouter.RunShippedComments(ctx, appScheduleSchedulerInterval(logger)); err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("shipped comments stopped", slog.String("error", err.Error()))
			}
		})
	})

	// Keeps the shared security posture warm so the first page after idle is fast.
	// Only a cache warmer: with no apps the first page computes cold and cheaply.
	startWhenUsed(ctx, logger, "summary warmer", func(c context.Context) (bool, error) { return db.CountApps(c) > 0, nil }, func() { apiRouter.StartSummaryWarmer(ctx) })

	// Drops undo entries for deleted apps and databases once their window passes.
	apiRouter.StartRecentlyDeletedSweeper(ctx)

	// Git OAuth access tokens refresh ahead of expiry; pasted tokens report their expiry.
	safego.Go("git credential refresh", func() {
		if err := apiRouter.RunGitCredentialRefresh(ctx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("git credential refresh stopped", slog.String("error", err.Error()))
		}
	})

	// Lists provider accounts on a timer so machine state and node links stay current; idle when the interval is 0.
	apiRouter.StartProviderPoolRefresh(ctx)

	// Token expiry reminders and revocation of rotated tokens after their grace.
	apiRouter.StartTokenExpiryReminders(ctx)

	// The per-request expiry check already blocks stale approvals; this sweep only updates UI state.
	apiRouter.StartDeployApprovalExpirySweep(ctx, deployApprovalSweepInterval(logger))

	apiRouter.StartAutoPromoteSweep(ctx)
}

// serve serves HTTP and runs the reconcile engine until shutdown.
func (s *bootState) serve() error {
	ctx, logger := s.ctx, s.logger
	client := s.client
	engine := s.engine
	httpServer := s.httpServer
	events := resilientEvents(ctx, client.Events, logger)

	serveErrs := make(chan error, 1)
	go func() {
		logger.Info("http api listening", slog.String("addr", httpServer.Addr))
		exposedHTTPAddrWarning.warn(logger, httpServer.Addr, runningInContainer())
		err := httpServer.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErrs <- err
			return
		}
		serveErrs <- nil
	}()

	if len(s.deferredQueue) > 0 {
		safego.Go("deferred boot stages", func() { s.runDeferredStages(s.deferredQueue) })
	}

	healthy := time.AfterFunc(s.bootPolicy.HealthyAfter, func() { markBootHealthy(s.ledger, logger, dataDirFromEnv()) })
	defer healthy.Stop()

	engine.SetDrainTimeout(envDurationOr(logger, shutdownDrainEnv, defaultShutdownDrain))
	go func() {
		<-ctx.Done()
		// Gates stop first: a pass during the drain would start new deploys, and a webhook now gets a 503 (the poller gates that commit after restart).
		s.apiRouter.CancelCIGates()
		if n := s.apiRouter.BeginShutdown(); n > 0 {
			logger.Info("closed live streams for shutdown", slog.Int("streams", n))
		}
	}()
	rs, rsCtx := s.apiRouter.RuntimeSettings(), context.Background()
	engine.SetBootPasses(bootPassDelays(logger, rs.List(rsCtx, runtimesettings.KeyBootRechecks)), rs.Duration(rsCtx, runtimesettings.KeyBootEventRecheck))
	engine.SetResyncSource(resyncFromSettings(rsCtx, rs))
	engine.SetRequeueMaxSource(func() time.Duration { return rs.Duration(rsCtx, runtimesettings.KeyReconcileRequeueMax) })
	engine.SetWorkersSource(func() int { return rs.Int(rsCtx, runtimesettings.KeyReconcileWorkers) })
	engine.SetKindCapSource(func() int { return rs.Int(rsCtx, runtimesettings.KeyReconcileKindCap) })
	engine.SetRetryBudgetSource(func() int { return rs.Int(rsCtx, runtimesettings.KeyReconcileRetryBudget) })
	engine.SetRetryPolicySource(func() reconcile.RetryPolicy {
		return reconcile.RetryPolicy{
			Max:       rs.Int(rsCtx, runtimesettings.KeyReconcileRetryMax),
			Base:      time.Duration(rs.Int(rsCtx, runtimesettings.KeyReconcileRetryBaseMS)) * time.Millisecond,
			Cap:       time.Duration(rs.Int(rsCtx, runtimesettings.KeyReconcileRetryCapMS)) * time.Millisecond,
			PerMinute: rs.Int(rsCtx, runtimesettings.KeyReconcileRetryBudgetPerMinute),
		}
	})
	engine.SetEventDrivenSource(func() bool { return rs.Bool(rsCtx, runtimesettings.KeyReconcileEventDriven) })
	engine.SetStatusTimeoutSource(func() time.Duration { return rs.Duration(rsCtx, runtimesettings.KeyReconcileStatusTimeout) })
	agent.SetCallBoundsSource(func() agent.CallBounds {
		return agent.CallBounds{
			Read: rs.Duration(rsCtx, runtimesettings.KeyAgentReadTimeout), Call: rs.Duration(rsCtx, runtimesettings.KeyAgentCallTimeout),
			SlowRetry: rs.Duration(rsCtx, runtimesettings.KeyAgentSlowRetry), TripAfter: rs.Int(rsCtx, runtimesettings.KeyAgentSlowTripAfter),
		}
	})
	engineErr := engine.Run(ctx, events, resyncInterval)

	drainCtx, drainCancel := context.WithTimeout(context.Background(), envDurationOr(logger, shutdownDrainEnv, defaultShutdownDrain))
	if !s.apiRouter.WaitDeploys(drainCtx) {
		logger.Warn("shutdown drain limit reached with deploys still running, they resume as failed on next boot")
	}
	drainCancel()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), httpShutdownTimeout)
	defer cancel()
	if s.spreadNodes != nil && !s.spreadNodes.Close(shutdownCtx) {
		logger.Warn("shutdown limit reached with spread node calls still running")
	}
	// Gates record their skip rows through the database, which closes after run returns.
	if !s.apiRouter.ShutdownCIGates(shutdownCtx) {
		logger.Warn("shutdown limit reached with CI gates still ending")
	}
	if !s.apiRouter.ShutdownProxyRepos(shutdownCtx) {
		logger.Warn("shutdown limit reached with proxy repository checks still running")
	}
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("http server shutdown failed", slog.String("error", err.Error()))
	}
	if serveErr := <-serveErrs; serveErr != nil {
		logger.Error("http server error", slog.String("error", serveErr.Error()))
	}
	if err := ingressdriver.DefaultAccessLog().FlushVisitorHistoryFinal(); err != nil {
		logger.Warn("final visitor history flush failed", slog.String("error", err.Error()))
	}

	if errors.Is(engineErr, context.Canceled) {
		if s.restartRequested.Load() {
			return errRestartRequested
		}
		return nil // Ctrl+C / SIGTERM is a clean shutdown, not a failure
	}
	return engineErr
}

// storedDeployURLMode reads the stored copies mode each pass; "" lets the env seed apply.
func storedDeployURLMode(db interface {
	GetDeployURLCopiesMode(context.Context) (string, error)
}) func(context.Context) string {
	return func(ctx context.Context) string {
		m, err := db.GetDeployURLCopiesMode(ctx)
		if err != nil {
			return ""
		}
		return m
	}
}

// bootPassDelays parses the offsets of the extra post-start passes from the saved setting.
func bootPassDelays(logger *slog.Logger, items []string) []time.Duration {
	var out []time.Duration
	for _, part := range items {
		d, err := time.ParseDuration(strings.TrimSpace(part))
		if err != nil || d < 0 {
			logger.Warn("invalid boot pass delay, skipping", slog.String("key", runtimesettings.KeyBootRechecks), slog.String("value", part))
			continue
		}
		out = append(out, d)
	}
	return out
}

// resyncFromSettings reads the live resync interval each tick; zero keeps the boot default.
func resyncFromSettings(ctx context.Context, rs *runtimesettings.Service) func() time.Duration {
	return func() time.Duration {
		return time.Duration(rs.Int(ctx, runtimesettings.KeyReconcileResyncSeconds)) * time.Second
	}
}
