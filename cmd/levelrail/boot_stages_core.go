package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/agent/migrationpb"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/cpbackup"
	"github.com/glincker/levelrail/internal/deploylog"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/integrity"
	"github.com/glincker/levelrail/internal/migrateagent"
	"github.com/glincker/levelrail/internal/pages"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/release"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/upgradehistory"
	"github.com/glincker/levelrail/internal/webpush"
	"github.com/glincker/levelrail/kit/netguard"
)

// openStore opens the SQLite store and records upgrade history.
func (s *bootState) openStore() error {
	ctx, logger := s.ctx, s.logger
	obs := upgradehistory.Observed{SchemaBefore: -1}
	db, err := openStoreObserved(ctx, &obs)
	if errors.Is(err, store.ErrSchemaNewer) {
		return newDowngradeRefusal(ctx, dataDirFromEnv())
	}
	if err != nil {
		return classifyStoreError(err, 0)
	}
	s.later(func() {
		if cerr := db.Close(); cerr != nil {
			logger.Error("closing store", slog.String("error", cerr.Error()))
		}
	})
	recordUpgradeHistory(ctx, db, obs, logger)
	release.Install(db, release.ModeFromEnv(), logger)
	applyTakeoverBoot(ctx, db, logger)
	importSelfUpgradeJournal(ctx, db, logger)
	resolveServerProfile(ctx, db, logger)
	if err := api.LoadBetaFeatures(ctx, db); err != nil {
		logger.Warn("beta feature switches not loaded", slog.String("error", err.Error()))
	}
	// Fails the boot: starting without it could publish a tunnel an admin parked.
	if err := settleTunnelUpgrade(ctx, db, logger); err != nil {
		return err
	}

	if moved, merr := db.ReconcileInstanceHost(ctx, dataDirFromEnv()); merr != nil {
		logger.Warn("instance host check failed", slog.String("error", merr.Error()))
	} else if moved {
		logger.Warn("database restored onto a new host: instance identity rotated, CLI tokens bound to the old one are refused until an owner confirms it is the same instance")
	}
	s.db = db
	dataDir := dataDirFromEnv()
	cpbackup.SweepRestoreWork(dataDir)
	s.integrity = integrity.NewService(db.DB, dataDir, cpbackup.NewManager(db, dataDir), logger)
	quick, full := integrity.IntervalsFromEnv(os.Getenv)
	go s.integrity.Run(ctx, quick, full)
	return nil
}

// openDocker creates the Docker client behind the privilege guard.
func (s *bootState) openDocker() error {
	ctx, logger := s.ctx, s.logger
	db := s.db
	// Resolved before the Docker client so every container created from the first pass carries it.
	instanceID, err := db.GetOrCreateInstanceID(ctx)
	if err != nil {
		logger.Warn("instance id not available: cross-instance Docker cleanup safety and rollback image holders are disabled", slog.String("error", err.Error()))
	}

	// Reconcilers still use Docker while draining, so the guard outlives the shutdown signal.
	guard, err := bootDockerGuard(context.WithoutCancel(ctx), logger, db)
	if err != nil {
		return err
	}
	if guard.Server != nil {
		s.later(func() { _ = guard.Server.Close() })
	}
	clientOpts := guardClientOptions(guard)
	if instanceID != "" {
		clientOpts = append(clientOpts, docker.WithInstanceLabel(spec.InstanceLabelKey, instanceID))
	}
	client, err := docker.NewClient(clientOpts...)
	if err != nil {
		return err
	}
	s.later(func() {
		if cerr := client.Close(); cerr != nil {
			logger.Error("closing docker client", slog.String("error", cerr.Error()))
		}
	})
	client.SetExternalApps(externalAppSource(db))
	dockerguard.LogPrivilege(ctx, logger, client)

	// Must run before anything below can create a new deploy attempt:
	// see RecoverInterruptedDeployAttempts' own doc comment.
	recoverInterruptedDeploys(ctx, db, logger)
	recoverInterruptedTemplateUpgrades(ctx, db, logger)
	recoverInterruptedRestores(ctx, db, logger)
	s.instanceID = instanceID
	s.guard = guard
	s.client = client
	return nil
}

// bootIdentity loads the brand and bootstraps the admin account.
func (s *bootState) bootIdentity() error {
	ctx, logger := s.ctx, s.logger
	db := s.db
	b, err := loadBrand()
	if err != nil {
		return err
	}

	// Counted first: on the boot that creates the admin, the password is not a leftover.
	usersBefore, _ := db.CountUsers(ctx)

	if err := bootstrapAdmin(ctx, db); err != nil {
		logger.Warn("admin account not bootstrapped", slog.String("error", err.Error()))
	}

	// Runs after bootstrapAdmin so an operator-set admin credential always wins over the dev fallback.
	if err := api.MaybeBootstrapDevAdmin(ctx, db, logger); err != nil {
		logger.Warn("dev admin account not bootstrapped", slog.String("error", err.Error()))
	}

	if err := applyLocalMode(ctx, logger, db); err != nil {
		return err
	}

	ensureSetupToken(ctx, logger, db)
	warnLeftoverAdminPassword(logger, usersBefore)

	// A missing dev-fixtures file is fine: it is an opt-in layer on dev mode.
	if err := api.MaybeSeedDevFixturesFromFile(ctx, db, logger, devFixturesFile()); err != nil {
		logger.Warn("dev fixtures not seeded", slog.String("error", err.Error()))
	}
	s.b = b
	return nil
}

// openTelemetryStores opens the telemetry and alerting stores.
func (s *bootState) openTelemetryStores() error {
	ctx, logger := s.ctx, s.logger
	telemetryDB, err := openTelemetryStore(ctx)
	if err != nil {
		return err
	}
	configureTelemetryTiers(telemetryDB)
	s.later(func() {
		if cerr := telemetryDB.Close(); cerr != nil {
			logger.Error("closing telemetry store", slog.String("error", cerr.Error()))
		}
	})

	// Shared by reference: a webhook build's live output must reach SSE viewers on the same subscriber set.
	deployRecorder := deploylog.NewRecorder(telemetryDB, logger)

	// Shared by reference so the publisher and the SSE subscribers see the same fan-out.
	logBroadcaster := telemetry.NewLogBroadcaster()

	alertingDB, err := openAlertingStore(ctx)
	if err != nil {
		return err
	}
	s.later(func() {
		if cerr := alertingDB.Close(); cerr != nil {
			logger.Error("closing alerting store", slog.String("error", cerr.Error()))
		}
	})
	s.telemetryDB = telemetryDB
	s.deployRecorder = deployRecorder
	s.logBroadcaster = logBroadcaster
	s.alertingDB = alertingDB
	seedDefaultAlerts(ctx, logger, alertingDB)
	return nil
}

// startAgentServer starts the node agent gRPC server.
func (s *bootState) startAgentServer() error {
	ctx, logger := s.ctx, s.logger
	client := s.client
	db := s.db
	// Built before node placement consumes it, so a control plane with no remote nodes still accepts agents.
	agentDataDir := os.Getenv("APP_DATA_DIR")
	if agentDataDir == "" {
		agentDataDir = defaultDataDir
	}
	s.openSecretsManager(agentDataDir)
	agentCA, err := loadOrGenerateAgentCA(ctx, logger, agentDataDir, s.secretsManager, db)
	if err != nil {
		return fmt.Errorf("load or generate agent CA: %w", err)
	}
	agentRegistry := agent.NewRegistry()
	if id := readLocalNodeID(agentDataDir); id != "" {
		agentRegistry.SetLocal(id, agent.NewLocal(client))
	}
	var agentServerRef atomic.Pointer[agent.Server]
	bootAdvertiseHost := advertiseHostFromStore(ctx, db)
	agentCreds, err := agent.NewServerCredentials(agentCA, []string{bootAdvertiseHost}, agentServerCertValidity,
		agent.WithLiveHosts(agentCertHosts(bootAdvertiseHost, db)),
		agent.WithRejectObserver(func(r agent.RejectedHandshake) {
			if srv := agentServerRef.Load(); srv != nil {
				srv.ObserveRejected(r)
			}
		}))
	if err != nil {
		return fmt.Errorf("build agent grpc credentials: %w", err)
	}
	agentListener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", agentListenAddr(ctx, db, readLocalNodeID(agentDataDir)))
	if err != nil {
		return fmt.Errorf("start agent grpc listener: %w", err)
	}
	agentGRPCServer := grpc.NewServer(grpc.Creds(agentCreds),
		// Transport backstop for the Heartbeat frame: a frozen agent fails PING too, not only heartbeats.
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    nodeKeepaliveTime(),
			Timeout: nodeKeepaliveTimeout(),
		}),
		// MinTime rejects agents that ping faster than their own keepalive interval allows.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             nodeKeepaliveTime() / 2,
			PermitWithoutStream: true,
		}),
	)
	meshEndpoints := newMeshEndpointBook(logger)
	hostReports := agent.NewHostReportStore()
	onboardingReports := agent.NewOnboardingStore()
	agentServer := agent.NewServer(agentCA, db, agentRegistry, logger, append(agentCertServerOptions(db), agent.WithGPUSink(db), agent.WithHostReportSink(hostReports), agent.WithOnboardingSink(onboardingReports), agent.WithSessionObserver(meshEndpoints.Observe), agentFenceOption(db, logger), imageDeliveryOption(db, s.client))...)
	agentServerRef.Store(agentServer)
	agentpb.RegisterAgentServiceServer(agentGRPCServer, agentServer)
	migrationAgent := migrateagent.NewService(db, agentCA, migrateagent.ConfigFromEnv(), logger, nil)
	migrationpb.RegisterMigrationServiceServer(agentGRPCServer, migrationAgent)
	go func() {
		logger.Info("agent grpc listening", slog.String("addr", agentListener.Addr().String()))
		if err := agentGRPCServer.Serve(agentListener); err != nil {
			logger.Error("agent grpc server stopped", slog.String("error", err.Error()))
		}
	}()
	// Fires early on SIGTERM so a well-behaved agent's GoAway completes during the rest of shutdown.
	go func() {
		<-ctx.Done()
		agentServer.NotifyShutdown()
	}()
	s.later(func() { stopAgentGRPCServer(agentGRPCServer, logger, agentGRPCShutdownTimeout) })
	s.agentDataDir = agentDataDir
	s.agentCA = agentCA
	s.agentRegistry = agentRegistry
	s.meshEndpoints = meshEndpoints
	s.hostReports = hostReports
	s.onboardingReports = onboardingReports
	s.agentServer = agentServer
	s.migrationAgent = migrationAgent
	return nil
}

// bootPluginSender reads the plugin manager per send, because plugins start after the notifiers are built.
type bootPluginSender struct{ s *bootState }

func (b bootPluginSender) SendPlugin(ctx context.Context, name, secret string, n alerting.PluginNotice) error {
	sender := pluginSenderFor(b.s.pluginMgr.Load())
	if sender == nil {
		return alerting.ErrPluginUnavailable
	}
	if n.Unsaved {
		ctx = plugin.WithoutBreakerCount(ctx)
	}
	return sender.SendPlugin(ctx, name, secret, n)
}

// pluginPublisher identifies an installed plugin by its signing key, or by its image when it is unsigned.
func pluginPublisher(st *plugin.SQLStore) alerting.PluginIdentity {
	return func(ctx context.Context, name string) (string, error) {
		rec, err := st.GetPlugin(ctx, name)
		if errors.Is(err, plugin.ErrNotFound) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if rec.KeyID != "" {
			return "key:" + rec.KeyID, nil
		}
		return "digest:" + rec.Digest, nil
	}
}

// loadSecretsAndNotifiers loads secrets and builds the notification senders.
func (s *bootState) loadSecretsAndNotifiers() {
	ctx, logger := s.ctx, s.logger
	alertingDB := s.alertingDB
	b := s.b
	db := s.db
	telemetryDB := s.telemetryDB
	secretsManager := s.secretsManager
	installAuditChainKey(ctx, logger, secretsManager)
	setupNotificationChannelSecrets(ctx, logger, alertingDB, secretsManager)
	alertingDB.SetPluginIdentity(pluginPublisher(plugin.NewSQLStore(db)))
	if err := alertingDB.BindPluginChannels(ctx); err != nil {
		logger.Error("tying plugin channels to their publisher failed, will retry on next start", slog.String("error", err.Error()))
	}

	// Always non-nil: email settings resolve on every send, so 'not configured' surfaces at send time.
	failoverThreshold, failoverCooldown := emailFailoverFromEnv()
	emailRecorder := newEmailDeliveryRecorder(db)
	emailSender := email.NewDynamicSender(emailConfigLoader(db, secretsManager, smtpConfigFromEnv())).
		WithProviders(emailProvidersLoader(db, secretsManager, smtpConfigFromEnv())).
		WithFailover(failoverThreshold, failoverCooldown).
		WithProviderHealth(emailRecorder).
		WithLogger(logger).
		WithRecorder(emailRecorder).
		WithRetry(emailEnvInt("APP_EMAIL_RETRY_ATTEMPTS"), time.Duration(emailEnvInt("APP_EMAIL_RETRY_BASE_MS"))*time.Millisecond)
	installGitNetguard(runtimesettings.New(db, nil))
	notifyClient := netguard.NewClient()

	// Nil until a master key exists: the VAPID private key can only be stored through secretsManager.
	var pushSender alerting.PushSender
	var pushVAPIDPublicKey string
	if secretsManager != nil {
		publicKey, privateKey, err := webpush.EnsureVAPIDKeys(ctx, secretsManager)
		if err != nil {
			logger.Error("webpush: ensure vapid keys failed", slog.String("error", err.Error()))
		} else {
			pushVAPIDPublicKey = publicKey
			subscriber := b.SupportEmail
			if subscriber == "" {
				subscriber = b.SupportURL
			}
			pushSender = webpush.NewSender(db, publicKey, privateKey, subscriber, notifyClient, logger).WithPolicy(api.NewPushRecipients(db))
		}
	}

	deployDispatcher := alerting.NewDeployDispatcher(alertingDB, notifyClient, alerting.TemplatedSender{Sender: emailSender, Render: alertMailRenderer(db, *b)}, pushSender, logger).WithLogSources(telemetryDB, telemetryDB).WithReleaseContainers(s.client).WithOutcomeTracker(alerting.NewDeployOutcomeTracker()).WithEventFilter(pages.NewNotifyStore(alertingDB)).WithPlugins(bootPluginSender{s}).WithDashboardURL(previewURL(db)).WithDeployFacts(db).WithCommitterNotifier(&alerting.CommitterNotifier{Store: db, Sender: emailSender, DashboardURL: previewURL(db), Logger: logger}).WithFollowers(db)
	failSettings := runtimesettings.New(db, nil)
	alerting.NewChannelWatch(alertingDB, deployDispatcher, func(ctx context.Context) int {
		return failSettings.Int(ctx, runtimesettings.KeyAlertsChannelFailStreak)
	}, logger).WithAppOwners(db).Attach(alertingDB)
	actionLinks := alerting.NewActionLinks(secretsManager.DeriveKey("alert-action-links"), actionLinkBaseURL(),
		func(ctx context.Context) bool {
			return failSettings.Bool(ctx, runtimesettings.KeyAlertsActionLinksEnabled)
		},
		func(ctx context.Context) time.Duration {
			return failSettings.Duration(ctx, runtimesettings.KeyAlertsActionLinkTTL)
		}).WithSpentStore(db)
	deployDispatcher.WithActionLinks(actionLinks)
	if summaries := setupFailureSummaries(db, secretsManager, failSettings, b.Name, logger); summaries != nil {
		deployDispatcher.WithFailureSummarizer(failureSummaryHook(summaries, logger))
		s.failureSummaries = summaries
	}
	s.actionLinks = actionLinks
	s.emailSender = emailSender
	s.notifyClient = notifyClient
	s.pushSender = pushSender
	s.pushVAPIDPublicKey = pushVAPIDPublicKey
	s.deployDispatcher = deployDispatcher
}
