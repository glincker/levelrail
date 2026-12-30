package alerting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/changes"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/version"
	"github.com/glincker/levelrail/kit/upgrade"
)

// LogsSource is the narrow surface Engine needs to attach log lines to
// a firing crashloop event. *telemetry.Federator satisfies this
// structurally, the same as MetricsSource in evaluate.go.
type LogsSource interface {
	QueryLogs(ctx context.Context, resourceID string, from, to time.Time, query string) ([]telemetry.LogEntry, error)
}

// RuleStore is the narrow store surface Engine needs; *DB satisfies it structurally.
type RuleStore interface {
	ListEnabledRules(ctx context.Context) ([]Rule, error)
	UpdateState(ctx context.Context, id string, pendingSince, firingSince *time.Time, firing bool, evaluatedAt time.Time, value *float64) error
	RecordNotificationDelivery(ctx context.Context, d NotificationDelivery) error
	UpsertCertExpiryObservation(ctx context.Context, o CertExpiryObservation) error
	ListCertExpiryObservations(ctx context.Context, ruleID string) ([]CertExpiryObservation, error)
}

// crashloopLogLines surfaces the last 200 lines of a crashlooping
// container's logs.
const crashloopLogLines = 200

// crashloopLogLookback is 15 minutes, so the tail comes from this incident and not an earlier unrelated one.
const crashloopLogLookback = 15 * time.Minute

// Engine evaluates enabled rules each tick and notifies only on firing or resolved transitions, never on repeats.
type Engine struct {
	domainRules domainRuleDeps
	dbRules     databaseRuleDeps
	routing     *alertRouting
	actions     *ruleActions

	onFiring       func(context.Context, Rule)
	onAutoDisabled func(ctx context.Context, r Rule, app, reason string)

	cpuPolicy  func() CPUAlertPolicy
	logHazards func(context.Context) ([]string, bool)
	cpu        cpuStates
	// localCPUNode is watched even without a node record (mesh off).
	localCPUNode string

	rules            RuleStore
	metrics          MetricsSource
	logs             LogsSource
	tracker          *RestartTracker
	certs            CertSource
	nodes            NodeSource
	nodeServices     NodeServiceSource
	scheduledTasks   ScheduledTaskSource
	jobFailing       JobFailingSource
	jobFailingWindow func() time.Duration
	jobFailingLimit  func() int
	domainApps       AppDomainSource
	domainChecker    DomainCheckSource
	backups          BackupSource
	databaseHealth   DatabaseHealthSource
	deployFailures   DeployFailureSource
	monitorDowns     MonitorDownSource
	monitorUnknowns  MonitorDownSource
	appHealth        AppHealthSource
	queues           QueueSource
	services         ServiceLister
	defaultsOn       func(context.Context) bool
	defaultLimits    func(context.Context) DefaultThresholds
	advisories       AdvisorySource
	advisoryEnabled  func(context.Context) bool
	advisoryFloor    func(context.Context) string
	vulns            VulnSource
	traffic          trafficKinds
	newNotifier      func(Rule) Notifier
	logger           *slog.Logger

	// Both nil (the default) disables crashloop auto-rollback platform-wide.
	autoRollback        AutoRollbackStore
	autoRollbackNudger  deploy.ReconcileNudger
	autoRollbackTracker *AutoRollbackTracker

	// Kept separate from autoRollbackTracker: the two opt-ins are independent, so one must not suppress the other.
	sloAutoRollback        SLOAutoRollbackStore
	sloAutoRollbackNudger  deploy.ReconcileNudger
	sloAutoRollbackHistory SLOBurnHistoryRecorder
	sloAutoRollbackTracker *AutoRollbackTracker

	certExpiryWarningWindow     time.Duration
	certPolicy                  CertExpiryPolicy
	certMu                      sync.Mutex
	certFacts                   map[string][]CertFact
	certReminded                map[string]time.Time
	renotified                  map[string]time.Time
	escalated                   map[string]time.Time
	renotifyEvery               func(context.Context) time.Duration
	acks                        AckSource
	clock                       func() time.Time
	certRenewalStalledThreshold time.Duration
	patchStatusThreshold        float64
	nodeDiskSpaceThreshold      float64
	nodeCPUThreshold            float64
	nodeMemoryThreshold         float64
	nodePolicy                  func() NodeThresholdPolicy
	nodeOverrides               NodeThresholdOverrideSource
	nodeStreaks                 nodeStreaks
	domainHealthCheckInterval   time.Duration
	domainHealthThrottle        *domainHealthThrottle
	backupMissingGracePeriod    time.Duration

	cpBackups      ControlPlaneBackupSource
	cpBackupMaxAge time.Duration

	logArchive LogArchiveSource

	exportHealth         ExportHealthSource
	backupCopy           BackupCopySource
	backupCopyDefault    time.Duration
	backupSize           BackupSizeSource
	backupSizePolicy     func(context.Context) BackupSizePolicy
	costAnomaly          CostAnomalySource
	anomalyTracker       *budgetTracker
	unprotected          UnprotectedBackupSource
	unprotectedPolicy    func(context.Context) UnprotectedBackupPolicy
	replicaLag           ReplicaLagSource
	replicaLagLimit      func(context.Context) int
	backupDuration       BackupDurationSource
	backupDurationPolicy func(context.Context) BackupDurationPolicy
	durations            DurationSource
	durationsPolicy      func(context.Context) DurationRegressionPolicy

	registryRefresh RegistryRefreshSource
	dnsCredentials  DNSCredentialSource
	secretRefs      SecretRefSource
	secretExpiry    SecretExpirySource
	certWrites      CertWriteSource

	restoreDrills        RestoreDrillSource
	reconcilerLag        ReconcilerLagSource
	auditChain           AuditChainSource
	databaseAlerts       DatabaseAlertSource
	databaseAlertsPolicy DatabaseAlertPolicySource

	nodeCertWarning, nodeCertCritical time.Duration

	// versionSkew* back kind=version_skew rules, set via SetVersionSkew.
	// nil versionSkewSettings (the default) means the feature is off, the
	// same "absence degrades, never errors" shape logArchive above follows.
	versionSkewSettings VersionSkewSettingsSource
	versionSkewFetchers upgrade.Fetchers
	versionSkewCache    *upgrade.Cache

	emailDelivery EmailDeliverySource
	cleanup       CleanupSource
	upsPower      UPSSource
	meshLinks     MeshLinkSource
	meshLinkHold  func(context.Context) time.Duration
	meshTracker   meshLinkTracker
	queryWatches  QueryWatchSource

	// volumes and volumeThreshold back kind=volume_usage rules; the threshold is read per tick so a runtime setting change applies live.
	volumes      VolumeSource
	volumePolicy func() VolumePolicy

	budgets       BudgetSource
	budgetTracker *budgetTracker
	// watchTracker remembers which watches a firing query_watch rule already announced.
	watchTracker *budgetTracker

	// certServed and servedTracker back cert_served_mismatch, deduplicated per host.
	certServed    CertServedSource
	servedTracker *budgetTracker

	noise *NoiseControl

	changes     ChangeSource
	changesLink func(app string) string
	actionLinks *ActionLinks
	appContext  AppContextSource

	slo         SLOPolicy
	sloThrottle *domainHealthThrottle

	sloMu       sync.Mutex
	sloSeverity map[string]string

	logRule logRuleRuntime

	previewScope PreviewScopeSource
}

// NewEngine builds an Engine; a nil optional dependency disables only the rule kinds that need it.
// Zero thresholds fall back to their Default constants.
func NewEngine(rules RuleStore, metrics MetricsSource, logs LogsSource, tracker *RestartTracker, certs CertSource, scheduledTasks ScheduledTaskSource, certExpiryWarningWindow, certRenewalStalledThreshold time.Duration, nodes NodeSource, patchStatusThreshold, nodeDiskSpaceThreshold float64, nodeServices NodeServiceSource, nodeCPUThreshold, nodeMemoryThreshold float64, domainApps AppDomainSource, domainChecker DomainCheckSource, domainHealthCheckInterval time.Duration, backups BackupSource, backupMissingGracePeriod time.Duration, newNotifier func(Rule) Notifier, logger *slog.Logger) *Engine {
	if newNotifier == nil {
		newNotifier = func(r Rule) Notifier { return NewNotifier(nil, nil, nil, r) }
	}
	if logger == nil {
		logger = slog.Default()
	}
	if certExpiryWarningWindow <= 0 {
		certExpiryWarningWindow = DefaultCertExpiryWarningWindow
	}
	if certRenewalStalledThreshold <= 0 {
		certRenewalStalledThreshold = DefaultCertRenewalStalledThreshold
	}
	if patchStatusThreshold <= 0 {
		patchStatusThreshold = DefaultPatchStatusThreshold
	}
	if nodeDiskSpaceThreshold <= 0 {
		nodeDiskSpaceThreshold = DefaultNodeDiskSpaceThresholdPercent
	}
	if nodeCPUThreshold <= 0 {
		nodeCPUThreshold = DefaultNodeCPUThresholdPercent
	}
	if nodeMemoryThreshold <= 0 {
		nodeMemoryThreshold = DefaultNodeMemoryThresholdBytes
	}
	if domainHealthCheckInterval <= 0 {
		domainHealthCheckInterval = DefaultDomainHealthCheckInterval
	}
	if backupMissingGracePeriod <= 0 {
		backupMissingGracePeriod = DefaultBackupMissingGracePeriod
	}
	return &Engine{
		rules: rules, metrics: metrics, logs: logs, tracker: tracker, certs: certs, nodes: nodes, nodeServices: nodeServices, scheduledTasks: scheduledTasks,
		domainApps: domainApps, domainChecker: domainChecker, backups: backups,
		autoRollbackTracker:    NewAutoRollbackTracker(),
		sloAutoRollbackTracker: NewAutoRollbackTracker(),
		newNotifier:            newNotifier, logger: logger,
		certExpiryWarningWindow: certExpiryWarningWindow, certRenewalStalledThreshold: certRenewalStalledThreshold,
		patchStatusThreshold: patchStatusThreshold, nodeDiskSpaceThreshold: nodeDiskSpaceThreshold,
		nodeCPUThreshold: nodeCPUThreshold, nodeMemoryThreshold: nodeMemoryThreshold,
		domainHealthCheckInterval: domainHealthCheckInterval, domainHealthThrottle: newDomainHealthThrottle(),
		backupMissingGracePeriod: backupMissingGracePeriod,
		slo:                      SLOPolicyFromEnv(), sloThrottle: newDomainHealthThrottle(), sloSeverity: make(map[string]string),
		logRule: newLogRuleRuntime(),
	}
}

// SetAutoRollback enables crashloop auto-rollback; a setter so optional wiring leaves NewEngine's signature alone.
func (e *Engine) SetAutoRollback(st AutoRollbackStore, nudger deploy.ReconcileNudger) {
	e.autoRollback = st
	e.autoRollbackNudger = nudger
}

// SetOnFiring calls fn once each time a rule starts firing.
func (e *Engine) SetOnFiring(fn func(context.Context, Rule)) { e.onFiring = fn }

// SetSLOBurnAutoRollback enables SLO-burn auto-rollback; history must be a separate *DB from st.
func (e *Engine) SetSLOBurnAutoRollback(st SLOAutoRollbackStore, nudger deploy.ReconcileNudger, history SLOBurnHistoryRecorder) {
	e.sloAutoRollback = st
	e.sloAutoRollbackNudger = nudger
	e.sloAutoRollbackHistory = history
}

// SetControlPlaneBackups enables kind=control_plane_backup_stale rules. It is
// left unset when scheduled control plane backups are disabled, so those
// rules stay quiet. maxAge <= 0 falls back to DefaultControlPlaneBackupMaxAge.
func (e *Engine) SetControlPlaneBackups(src ControlPlaneBackupSource, maxAge time.Duration) {
	e.cpBackups = src
	e.cpBackupMaxAge = maxAge
}

// SetVolumeUsage enables kind=volume_usage rules; policy returns the current limits.
func (e *Engine) SetVolumeUsage(src VolumeSource, policy func() VolumePolicy) {
	e.volumes = src
	e.volumePolicy = policy
}

// SetLogArchive enables kind=log_archive_stale rules.
func (e *Engine) SetLogArchive(src LogArchiveSource) { e.logArchive = src }

// SetRegistryRefresh enables kind=registry_refresh_failing rules.
func (e *Engine) SetRegistryRefresh(src RegistryRefreshSource) { e.registryRefresh = src }

// SetDNSCredentials enables kind=dns_credential_failing rules.
func (e *Engine) SetDNSCredentials(src DNSCredentialSource) { e.dnsCredentials = src }

// SetSecretRefs enables kind=secret_ref_failing rules.
func (e *Engine) SetSecretRefs(src SecretRefSource) { e.secretRefs = src }

// SetSecretExpiry enables kind=secret_expiring rules.
func (e *Engine) SetSecretExpiry(src SecretExpirySource) { e.secretExpiry = src }

// SetCertWrites enables kind=cert_write_failing rules.
func (e *Engine) SetCertWrites(src CertWriteSource) { e.certWrites = src }

// SetExportHealth enables kind=export_behind rules.
func (e *Engine) SetExportHealth(src ExportHealthSource) { e.exportHealth = src }

// SetBackupCopy enables kind=backup_copy_behind rules; defaultLag applies when a rule sets no ForDuration.
func (e *Engine) SetBackupCopy(src BackupCopySource, defaultLag time.Duration) {
	e.backupCopy, e.backupCopyDefault = src, defaultLag
}

// SetBackupSizeAnomaly enables kind=backup_size_anomaly rules; policy is read on every tick so settings apply live.
func (e *Engine) SetBackupSizeAnomaly(src BackupSizeSource, policy func(context.Context) BackupSizePolicy) {
	e.backupSize, e.backupSizePolicy = src, policy
}

// SetBackupUnprotected enables kind=backup_unprotected rules; policy is read on every tick so settings apply live.
func (e *Engine) SetBackupUnprotected(src UnprotectedBackupSource, policy func(context.Context) UnprotectedBackupPolicy) {
	e.unprotected, e.unprotectedPolicy = src, policy
}

// SetDurationRegression enables kind=deploy_duration_regression rules; policy is read on every tick so settings apply live.
func (e *Engine) SetDurationRegression(src DurationSource, policy func(context.Context) DurationRegressionPolicy) {
	e.durations, e.durationsPolicy = src, policy
}

// SetDatabaseAlerts enables the database health rule kinds; policy is read on every tick so settings apply live.
func (e *Engine) SetDatabaseAlerts(src DatabaseAlertSource, policy DatabaseAlertPolicySource) {
	e.databaseAlerts, e.databaseAlertsPolicy = src, policy
}

// SetReconcilerLag enables kind=reconciler_lagging rules.
func (e *Engine) SetReconcilerLag(src ReconcilerLagSource) { e.reconcilerLag = src }

// SetAuditChain enables kind=audit_chain_broken rules.
func (e *Engine) SetAuditChain(src AuditChainSource) { e.auditChain = src }

// SetRestoreDrills enables kind=restore_drill_failed rules.
func (e *Engine) SetRestoreDrills(src RestoreDrillSource) { e.restoreDrills = src }

// SetVersionSkew enables kind=version_skew rules using the shared GitHub update lookup.
func (e *Engine) SetVersionSkew(settings VersionSkewSettingsSource, fetchers upgrade.Fetchers) {
	e.versionSkewSettings = settings
	e.versionSkewFetchers = fetchers
	e.versionSkewCache = upgrade.NewCache()
}

// SetEmailDelivery enables kind=email_delivery_failing rules.
func (e *Engine) SetEmailDelivery(src EmailDeliverySource) { e.emailDelivery = src }

// SetQueryWatches enables kind=query_watch rules.
func (e *Engine) SetQueryWatches(src QueryWatchSource) {
	e.queryWatches = src
	e.watchTracker = newBudgetTracker()
}

// SetCertServed replaces the served certificate check source, the process-wide holder by default.
func (e *Engine) SetCertServed(src CertServedSource) { e.certServed = src }

// SetCleanup enables kind=cleanup_failing rules.
func (e *Engine) SetCleanup(src CleanupSource) { e.cleanup = src }

// SetUPSPower enables kind=ups_on_battery rules.
func (e *Engine) SetUPSPower(src UPSSource) { e.upsPower = src }

// SetMeshLinks enables kind=mesh_link_down rules; hold is read per tick.
func (e *Engine) SetMeshLinks(src MeshLinkSource, hold func(context.Context) time.Duration) {
	e.meshLinks, e.meshLinkHold = src, hold
}

// SetQueues wires the source the queue rules read; unset keeps them inert.
func (e *Engine) SetQueues(src QueueSource) { e.queues = src }

// SetAppHealth wires the source the app_unhealthy rule reads; unset keeps the rule inert.
func (e *Engine) SetAppHealth(src AppHealthSource) { e.appHealth = src }

// SetDefaultAlerts wires the services behind the platform-wide 5xx rule, the live master switch and the live thresholds.
func (e *Engine) SetDefaultAlerts(services ServiceLister, on func(context.Context) bool, limits func(context.Context) DefaultThresholds) {
	e.services, e.defaultsOn, e.defaultLimits = services, on, limits
}

func (e *Engine) defaultThresholds(ctx context.Context) DefaultThresholds {
	if e.defaultLimits == nil {
		return DefaultThresholds{}
	}
	return e.defaultLimits(ctx)
}

// SetMonitorDowns wires the source the monitor_down rule reads; unset keeps the rule inert.
func (e *Engine) SetMonitorDowns(src MonitorDownSource) { e.monitorDowns = src }

// SetMonitorUnknowns wires the source the monitor_unknown rule reads; unset keeps the rule inert.
func (e *Engine) SetMonitorUnknowns(src MonitorDownSource) { e.monitorUnknowns = src }

// SetDeployFailures wires the source the deploy_failed rule reads.
func (e *Engine) SetDeployFailures(src DeployFailureSource) { e.deployFailures = src }

// SetDatabaseHealth wires the live probe the database_connections and database_disk rules read.
func (e *Engine) SetDatabaseHealth(src DatabaseHealthSource) { e.databaseHealth = src }

// SetBudgets enables kind=budget_threshold rules.
func (e *Engine) SetBudgets(src BudgetSource) {
	e.budgets = src
	e.budgetTracker = newBudgetTracker()
}

// SetCostAnomaly enables kind=cost_anomaly rules; the source reads its thresholds live.
func (e *Engine) SetCostAnomaly(src CostAnomalySource) {
	e.costAnomaly = src
	e.anomalyTracker = newBudgetTracker()
}

// SetNodeCertThresholds sets the default warning window and critical
// threshold for kind=node_cert_expiring rules. Zero keeps the defaults.
func (e *Engine) SetNodeCertThresholds(warning, critical time.Duration) {
	e.nodeCertWarning, e.nodeCertCritical = warning, critical
}

// ChangeSource reports what changed on an app before an alert fired.
// *changes.Aggregator satisfies it.
type ChangeSource interface {
	Collect(ctx context.Context, app string, until time.Time) changes.Result
}

// SetChanges attaches a "recent changes" section to firing app alerts. link,
// when non-nil, maps an app name to its dashboard URL.
func (e *Engine) SetChanges(src ChangeSource, link func(app string) string) {
	e.changes, e.changesLink = src, link
}

// SetCertExpiryPolicy turns on the quieter cert_expiry behavior: one window per certificate, platform-managed certificates skipped, and a rate-limited reminder.
func (e *Engine) SetCertExpiryPolicy(p CertExpiryPolicy) {
	p.Enabled = true
	if e.traffic.acme != nil && p.ACME == nil {
		p.ACME = e.traffic.acme
	}
	e.certPolicy = p
}

func (e *Engine) now() time.Time {
	if e.clock != nil {
		return e.clock()
	}
	return time.Now()
}

func (e *Engine) setCertFacts(id string, f []CertFact) {
	e.certMu.Lock()
	defer e.certMu.Unlock()
	if e.certFacts == nil {
		e.certFacts = map[string][]CertFact{}
	}
	e.certFacts[id] = f
}

func (e *Engine) takeCertFacts(id string) []CertFact {
	e.certMu.Lock()
	defer e.certMu.Unlock()
	return e.certFacts[id]
}

// certReminderDue records the first sighting without notifying and then allows one reminder per interval.
func (e *Engine) certReminderDue(id string, now time.Time) bool {
	e.certMu.Lock()
	defer e.certMu.Unlock()
	if e.certReminded == nil {
		e.certReminded = map[string]time.Time{}
	}
	last, seen := e.certReminded[id]
	if !seen {
		e.certReminded[id] = now
		return false
	}
	if e.certPolicy.ReminderInterval <= 0 || now.Sub(last) < e.certPolicy.ReminderInterval {
		return false
	}
	e.certReminded[id] = now
	return true
}

func (e *Engine) certReminderReset(id string, now time.Time, keep bool) {
	e.certMu.Lock()
	defer e.certMu.Unlock()
	if e.certReminded == nil {
		e.certReminded = map[string]time.Time{}
	}
	if keep {
		e.certReminded[id] = now
		return
	}
	delete(e.certReminded, id)
}

// SetNoiseControl enables silences, grouping, flapping control and alert
// history. Unset, every transition notifies directly.
func (e *Engine) SetNoiseControl(n *NoiseControl) {
	e.noise = n
	if n != nil {
		n.enrich = e.enrichEvent
	}
}

// Tick evaluates every enabled rule once; one rule's error is joined into the result and never stops the others.
func (e *Engine) Tick(ctx context.Context) error {
	rules, err := e.rules.ListEnabledRules(ctx)
	if err != nil {
		return fmt.Errorf("alerting: list enabled rules: %w", err)
	}

	now := e.now()
	var errs []error
	if e.noise != nil {
		live := make(map[string]bool, len(rules))
		for _, r := range rules {
			live[r.ID] = e.defaultsOn == nil || !IsDefaultRule(r) || e.defaultsOn(ctx)
		}
		e.noise.forgetGone(live)
		defer e.noise.Sweep(ctx, now, e.sendEvent)
	}

	// One preview lookup per tick, and only default rules see it.
	lookup := sync.OnceValue(func() PreviewScope { return loadPreviewScope(ctx, e.previewScope, e.logger) })

	for _, r := range rules {
		if ctx.Err() != nil {
			break
		}
		if e.defaultsOn != nil && IsDefaultRule(r) && !e.defaultsOn(ctx) {
			continue
		}
		if r.Kind == KindJobFailing {
			if err := e.tickJobFailing(ctx, r, now); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		var next Rule
		var certNotices, patchNotices, diskSpaceNotices, resourceUsageNotices, domainHealthNotices, nodeNotices []string
		var taskFailureNotice, backupMissingNoticeText, sloNotice, versionSkewNotice string
		var budgetKeys, watchIDs, servedHosts []string
		var certSuperseded bool
		var previews PreviewScope
		if IsDefaultRule(r) && previewScopedKind(r) {
			previews = lookup()
		}
		switch r.Kind {
		case KindThreshold:
			retired, rerr := e.retireOrphanDatabaseRule(ctx, r, now)
			if rerr != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, rerr))
			}
			// An unknown link state does not notify either.
			if retired || rerr != nil {
				continue
			}
			if r.ID == DefaultErrorRateRuleID && r.ResourceID == DefaultRuleResource {
				if e.services == nil {
					continue
				}
				svcs, lerr := e.services.ListDesiredServices(ctx)
				if lerr != nil {
					errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, lerr))
					continue
				}
				names := make([]string, 0, len(svcs))
				for _, s := range withoutServices(svcs, previews.Services) {
					names = append(names, s.Name)
				}
				next, backupMissingNoticeText, err = EvaluateErrorRateAll(ctx, e.metrics, names, r, e.defaultThresholds(ctx), now)
			} else {
				next, err = EvaluateThreshold(ctx, e.metrics, r, now)
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindCrashloop:
			if r.ID == DefaultCrashloopRuleID && r.ResourceID == DefaultRuleResource {
				next, backupMissingNoticeText = EvaluateCrashloopAll(e.tracker.without(previews.Services), r, e.defaultThresholds(ctx).CrashloopRestarts, now)
			} else {
				next, backupMissingNoticeText = evaluateCrashloop(e.tracker, r, now)
			}
		case KindOOMKilled:
			next = EvaluateOOMKilled(e.tracker, r, now)
		case KindCertExpiry:
			if e.certs == nil {
				e.logger.Warn("alerting: cert_expiry rule found but no cert source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			window := e.certExpiryWarningWindow
			if r.ForDuration > 0 {
				window = r.ForDuration // per-rule lead time, so escalating cert rules each warn at their own day count
			}
			policy := e.certPolicy
			if policy.Enabled {
				policy.Windows = certRuleWindows(rules, e.certExpiryWarningWindow)
			}
			var certRes CertEvalResult
			next, certRes, err = EvaluateCertExpiryPolicy(ctx, e.certs, e.rules, r, window, e.certRenewalStalledThreshold, now, e.logger, policy)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
			certNotices, certSuperseded = certRes.Notices, certRes.Superseded
			e.setCertFacts(r.ID, certRes.Facts)
		case KindPatchStatus:
			if e.nodes == nil {
				e.logger.Warn("alerting: patch_status rule found but no node source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			next, patchNotices, err = EvaluatePatchStatus(ctx, e.nodes, e.metrics, r, e.patchStatusThreshold, now, e.logger)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindScheduledTaskFailure:
			if e.scheduledTasks == nil {
				e.logger.Warn("alerting: scheduled_task_failure rule found but no scheduled task source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			next, taskFailureNotice, err = EvaluateScheduledTaskFailure(ctx, e.scheduledTasks, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindScheduledTaskMissed, KindScheduledTaskRunningLong:
			if e.scheduledTasks == nil {
				e.logger.Warn("alerting: scheduled task health rule found but no scheduled task source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			next, taskFailureNotice, err = EvaluateScheduledTaskHealth(ctx, e.scheduledTasks, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindNodeDiskSpace:
			if e.nodes == nil {
				e.logger.Warn("alerting: node_disk_space rule found but no node source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			diskLimit := e.nodeDiskSpaceThreshold
			if e.nodePolicy != nil {
				diskLimit = e.nodePolicy().DiskPercent
			}
			next, diskSpaceNotices, err = EvaluateNodeDiskSpaceWithOverrides(ctx, e.nodes, e.metrics, r, diskLimit, e.loadNodeOverrides(ctx), now, e.logger)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindNodeOffline:
			if e.nodes == nil {
				e.logger.Warn("alerting: node_offline rule found but no node source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			next, nodeNotices, err = EvaluateNodeOffline(ctx, e.nodes, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindNodeCertExpiring:
			if e.nodes == nil {
				e.logger.Warn("alerting: node_cert_expiring rule found but no node source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			warning, critical := e.nodeCertWarning, e.nodeCertCritical
			if warning <= 0 {
				warning = DefaultNodeCertWarning
			}
			if critical <= 0 {
				critical = DefaultNodeCertCritical
			}
			next, nodeNotices, err = EvaluateNodeCertExpiring(ctx, e.nodes, r, warning, critical, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindNodeResourceUsage:
			if e.nodes == nil || e.nodeServices == nil {
				e.logger.Warn("alerting: node_resource_usage rule found but no node/service source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			next, resourceUsageNotices, err = EvaluateNodeResourceUsage(ctx, e.nodes, e.nodeServices, e.metrics, r, e.nodeCPUThreshold, e.nodeMemoryThreshold, now, e.logger)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindNodeCPU, KindNodeMemory:
			if e.nodes == nil || e.nodePolicy == nil {
				e.logger.Warn("alerting: node pressure rule found but no node source or threshold policy configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			var streaks map[string]int
			next, resourceUsageNotices, streaks, err = EvaluateNodePressure(ctx, e.nodes, e.nodeServices, e.metrics, r, e.nodePolicy(), e.loadNodeOverrides(ctx), e.nodeStreaks.get(r.ID), now, e.logger)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
			e.nodeStreaks.put(r.ID, streaks)
		case KindDockerLogHazard:
			next, backupMissingNoticeText = e.evaluateLogHazard(ctx, r, now)
		case KindCPUPressure:
			if e.cpuPolicy == nil {
				e.logger.Warn("alerting: cpu_pressure rule found but no CPU alert policy configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			next, resourceUsageNotices, err = e.evaluateCPURule(ctx, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindDomainHealth:
			if e.domainApps == nil || e.domainChecker == nil {
				e.logger.Warn("alerting: domain_health rule found but no app/domain check source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			if !e.domainHealthThrottle.ready(r.ID, e.domainHealthCheckInterval, now) {
				continue
			}
			next, domainHealthNotices, err = EvaluateDomainHealth(ctx, e.domainApps, e.domainChecker, r, now, e.logger)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindBackupMissing:
			if e.backups == nil {
				e.logger.Warn("alerting: backup_missing rule found but no backup source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			next, backupMissingNoticeText, err = EvaluateBackupMissing(ctx, e.backups, r, e.backupMissingGracePeriod, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindDatabaseConnections, KindDatabaseDisk, KindDatabaseBackupFailing, KindDatabaseDown, KindDatabaseBackupStale, KindPoolerSaturated, KindBackupFailed:
			next, backupMissingNoticeText, err = EvaluateDatabaseRuleAll(ctx, e.databaseHealth, backupsWithout(e.backups, previews.Databases), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindVolumeUsage:
			if e.volumes == nil || e.volumePolicy == nil || e.metrics == nil {
				e.logger.Warn("alerting: volume_usage rule found but no volume source configured, skipping", slog.String("rule_id", r.ID))
				continue
			}
			var volumeNotices []string
			next, volumeNotices, err = EvaluateVolumeUsage(ctx, e.volumes, e.metrics, e.backups, r, e.volumePolicy(), now, e.logger)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
			backupMissingNoticeText = strings.Join(volumeNotices, "; ")
		case KindDeployFailed:
			if e.deployFailures == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateDeployFailed(ctx, previewFreeDeploys{e.deployFailures, previews.Services}, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindMonitorDown:
			if e.monitorDowns == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateMonitorDown(ctx, e.monitorDowns, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindMonitorUnknown:
			if e.monitorUnknowns == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateMonitorUnknown(ctx, e.monitorUnknowns, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindQueueBacklog, KindQueueFailures:
			if e.queues == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateQueueRule(ctx, e.queues, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindAppUnhealthy:
			if e.appHealth == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateAppUnhealthy(ctx, previewFreeHealth{e.appHealth, previews.Services}, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindAdvisoryMatch:
			if e.advisories == nil || e.advisoryEnabled == nil || e.advisoryFloor == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateAdvisoryMatch(ctx, e.advisories, e.advisoryEnabled(ctx), e.advisoryFloor(ctx), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindVulnNewCritical:
			if e.vulns == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateVulnNewCritical(ctx, e.vulns, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindSLOBurn:
			if !e.sloThrottle.ready(r.ID, e.slo.EvalEvery, now) {
				continue
			}
			next, sloNotice, err = EvaluateSLOBurn(ctx, e.metrics, r, e.slo, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindLogPattern, KindLogLevelRate:
			if e.logs == nil {
				continue
			}
			var skip bool
			next, skip, err = e.evaluateLogRule(ctx, r, now)
			if skip {
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindControlPlaneBackupStale:
			if e.cpBackups == nil {
				// Scheduled backups are disabled: nothing to be stale.
				continue
			}
			next, backupMissingNoticeText, err = EvaluateControlPlaneBackupStale(e.cpBackups, r, e.cpBackupMaxAge, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindLogArchiveStale:
			if e.logArchive == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateLogArchiveStale(ctx, e.logArchive, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindExportBehind:
			if e.exportHealth == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateExportBehind(ctx, e.exportHealth, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindBackupCopyBehind:
			if e.backupCopy == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateBackupCopyBehind(ctx, e.backupCopy, e.backupCopyDefault, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindBackupSizeAnomaly:
			if e.backupSize == nil || e.backupSizePolicy == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateBackupSizeAnomaly(ctx, e.backupSize, e.backupSizePolicy(ctx), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindReplicaLag:
			if e.replicaLag == nil || e.replicaLagLimit == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateReplicaLag(ctx, e.replicaLag, e.replicaLagLimit(ctx), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindBackupDuration:
			if e.backupDuration == nil || e.backupDurationPolicy == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateBackupDuration(ctx, e.backupDuration, e.backupDurationPolicy(ctx), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindBackupUnprotected:
			if e.unprotected == nil || e.unprotectedPolicy == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateBackupUnprotected(ctx, e.unprotected, e.unprotectedPolicy(ctx), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindDeployDurationRegression:
			if e.durations == nil || e.durationsPolicy == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateDeployDurationRegression(ctx, e.durations, e.durationsPolicy(ctx), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindRegistryRefreshFailing:
			if e.registryRefresh == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateRegistryRefreshFailing(ctx, e.registryRefresh, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindDNSCredentialFailing:
			if e.dnsCredentials == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateDNSCredentialFailing(ctx, e.dnsCredentials, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindCertServedMismatch:
			src := e.certServed
			if src == nil {
				src = DefaultCertServedHealth()
			}
			if e.servedTracker == nil {
				e.servedTracker = newBudgetTracker()
			}
			next, backupMissingNoticeText, servedHosts, err = EvaluateCertServed(ctx, src, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindCertWriteFailing:
			if e.certWrites == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateCertWriteFailing(ctx, e.certWrites, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindSecretRefFailing:
			if e.secretRefs == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateSecretRefFailing(ctx, e.secretRefs, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindSecretExpiring:
			if e.secretExpiry == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateSecretExpiring(ctx, e.secretExpiry, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindDatabaseCrashLoop, KindDatabaseDiskGrowth, KindDatabaseConnectionsSaturated, KindDatabaseBackupMissing, KindDatabaseCacheHitLow, KindDatabaseLongQueries:
			if e.databaseAlerts == nil || e.databaseAlertsPolicy == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateDatabaseAlert(ctx, previewFreeDatabaseAlerts{e.databaseAlerts, previews.Databases}, e.databaseAlertsPolicy(ctx), r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindReconcilerLagging:
			if e.reconcilerLag == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateReconcilerLagging(ctx, e.reconcilerLag, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindAuditChainBroken:
			if e.auditChain == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateAuditChainBroken(ctx, e.auditChain, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindRestoreDrillFailed:
			if e.restoreDrills == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateRestoreDrillFailed(ctx, e.restoreDrills, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindVersionSkew:
			if e.versionSkewSettings == nil {
				continue
			}
			next, versionSkewNotice, err = EvaluateVersionSkew(ctx, e.versionSkewSettings, e.versionSkewFetchers, e.versionSkewCache, r, version.Version, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindEmailDeliveryFailing:
			if e.emailDelivery == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateEmailDeliveryFailing(ctx, e.emailDelivery, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindQueryWatch:
			if e.queryWatches == nil {
				continue
			}
			next, backupMissingNoticeText, watchIDs, err = EvaluateQueryWatch(ctx, e.queryWatches, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindCleanupFailing:
			if e.cleanup == nil {
				continue
			}
			next, backupMissingNoticeText, err = EvaluateCleanupFailing(ctx, e.cleanup, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindUPSOnBattery:
			if e.upsPower == nil {
				continue
			}
			next, backupMissingNoticeText = EvaluateUPSOnBattery(e.upsPower, r, now)
		case KindMeshLinkDown:
			if e.meshLinks == nil {
				continue
			}
			next, backupMissingNoticeText, err = evaluateMeshLink(ctx, e.meshLinks, &e.meshTracker, r, e.meshLinkHold(ctx), now)
			if err != nil {
				errs = append(errs, err)
				continue
			}
		case KindCostAnomaly:
			if e.costAnomaly == nil {
				continue
			}
			next, backupMissingNoticeText, budgetKeys, err = EvaluateCostAnomaly(ctx, e.costAnomaly, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindBudgetThreshold:
			if e.budgets == nil {
				continue
			}
			next, nodeNotices, budgetKeys, err = EvaluateBudgetThreshold(ctx, e.budgets, r, now)
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
		case KindCertExpiring, KindCertRenewalStalled, KindDomainNotResolving, KindDomainTrafficDrop, KindParkedDomainCertExpiry, KindDomainRegistrationExpiry:
			if r.Kind == KindDomainTrafficDrop {
				retired, rerr := e.retireMovedDomainRule(ctx, r, now)
				if rerr != nil {
					errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, rerr))
				}
				if retired {
					continue
				}
			}
			var skip bool
			var notices []string
			next, notices, skip, err = e.evaluateTrafficKind(ctx, r, now)
			if skip {
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("rule %q: %w", r.ID, err))
				continue
			}
			if r.Kind == KindDomainNotResolving || r.Kind == KindDomainTrafficDrop {
				domainHealthNotices = notices
			} else {
				certNotices = notices
			}
		case KindNodeHostGuardrail:
			continue
		default:
			e.logger.Warn("alerting: rule has unknown kind, skipping", slog.String("rule_id", r.ID), slog.String("kind", string(r.Kind)))
			continue
		}

		if e.noise != nil {
			e.noise.restoreHeld(ctx, r, next, now)
			next = e.noise.ApplyStreak(r, next, now)
		}
		becameFiring := next.Firing && !r.Firing
		becameResolved := !next.Firing && r.Firing
		if becameResolved && r.FiringSince != nil {
			next.resolvedAfter = now.Sub(*r.FiringSince)
		}
		stillFiring := next.Firing && r.Firing

		if err := e.rules.UpdateState(ctx, r.ID, next.PendingSince, next.FiringSince, next.Firing, now, next.LastValue); err != nil {
			errs = append(errs, fmt.Errorf("rule %q: persist state: %w", r.ID, err))
			continue
		}

		switch {
		case becameFiring:
			e.renotifyMark(r.ID, now, true)
			if r.Kind == KindCertExpiry {
				e.certReminderReset(r.ID, now, true)
			}
			if r.Kind == KindSLOBurn {
				e.sloEscalated(r.ID, next.Severity)
			}
			if r.Kind == KindBudgetThreshold {
				e.budgetTracker.forget(r.ID)
				e.budgetTracker.record(r.ID, budgetKeys)
			}
			if r.Kind == KindQueryWatch {
				e.watchTracker.forget(r.ID)
				e.watchTracker.record(r.ID, watchIDs)
			}
			if r.Kind == KindCertServedMismatch {
				e.servedTracker.forget(r.ID)
				e.servedTracker.record(r.ID, servedHosts)
			}
			if r.Kind == KindCostAnomaly {
				e.anomalyTracker.forget(r.ID)
				e.anomalyTracker.record(r.ID, budgetKeys)
			}
			e.dispatch(ctx, next, false, certNotices, patchNotices, diskSpaceNotices, resourceUsageNotices, domainHealthNotices, nodeNotices, taskFailureNotice, backupMissingNoticeText, sloNotice, versionSkewNotice)
			e.runRuleAction(ctx, next)
			if e.onFiring != nil {
				e.onFiring(ctx, next)
			}
			if r.Kind == KindCrashloop && e.autoRollback != nil && r.ResourceID != DefaultRuleResource && e.tracker.webCrashlooping(r, now) {
				e.sendRollbackWarning(ctx, next, MaybeAutoRollback(ctx, e.autoRollback, e.autoRollbackNudger, e.autoRollbackTracker, next.ResourceID, e.logger))
			}
			if r.Kind == KindSLOBurn && e.sloAutoRollback != nil {
				e.sendRollbackWarning(ctx, next, MaybeAutoRollbackOnSLOBurn(ctx, e.sloAutoRollback, e.sloAutoRollbackHistory, e.sloAutoRollbackNudger, e.sloAutoRollbackTracker, next, sloNotice, e.logger))
			}
		case becameResolved:
			e.renotifyMark(r.ID, now, false)
			e.escalationMark(r.ID, time.Time{}, false)
			if r.Kind == KindCertExpiry {
				e.certReminderReset(r.ID, now, false)
				if certSuperseded {
					continue
				}
			}
			if r.Kind == KindSLOBurn {
				e.sloForget(r.ID)
			}
			if r.Kind == KindBudgetThreshold {
				e.budgetTracker.forget(r.ID)
			}
			if r.Kind == KindQueryWatch {
				e.watchTracker.forget(r.ID)
			}
			if r.Kind == KindCertServedMismatch {
				e.servedTracker.forget(r.ID)
			}
			if r.Kind == KindCostAnomaly {
				e.anomalyTracker.forget(r.ID)
			}
			e.dispatch(ctx, next, true, nil, nil, nil, nil, nil, nil, "", "", "", "")
		case stillFiring:
			if e.noise != nil && next.Enabled {
				e.noise.refreshHeld(ctx, e.buildEvent(next, false, certNotices, patchNotices, diskSpaceNotices, resourceUsageNotices, domainHealthNotices, nodeNotices, taskFailureNotice, backupMissingNoticeText, sloNotice, versionSkewNotice), now)
			}
			if e.escalationDue(ctx, next, now) {
				e.escalate(ctx, next, Event{Rule: next})
			}
			if e.renotifyDue(ctx, next, now) {
				e.dispatch(ctx, next, false, certNotices, patchNotices, diskSpaceNotices, resourceUsageNotices, domainHealthNotices, nodeNotices, taskFailureNotice, backupMissingNoticeText, sloNotice, versionSkewNotice)
			}
			if r.Kind == KindCertExpiry && e.certPolicy.Enabled && len(certNotices) > 0 && e.certReminderDue(r.ID, now) {
				e.dispatch(ctx, next, false, certNotices, nil, nil, nil, nil, nil, "", "", "", "")
			}
			if r.Kind == KindQueryWatch && e.watchTracker.record(r.ID, watchIDs) {
				e.dispatch(ctx, next, false, nil, nil, nil, nil, nil, nil, "", backupMissingNoticeText, "", "")
			}
			if r.Kind == KindCertServedMismatch && e.servedTracker.record(r.ID, servedHosts) {
				e.dispatch(ctx, next, false, nil, nil, nil, nil, nil, nil, "", backupMissingNoticeText, "", "")
			}
			if r.Kind == KindCostAnomaly && e.anomalyTracker.record(r.ID, budgetKeys) {
				e.dispatch(ctx, next, false, nil, nil, nil, nil, nil, nil, "", backupMissingNoticeText, "", "")
			}
			if r.Kind == KindBudgetThreshold && e.budgetTracker.record(r.ID, budgetKeys) {
				e.dispatch(ctx, next, false, nil, nil, nil, nil, nil, nodeNotices, "", "", "", "")
			}
			// A ticket-level SLO burn that worsens into a page-level one must
			// notify again: the operator only heard a warning so far.
			if r.Kind == KindSLOBurn && e.sloEscalated(r.ID, next.Severity) {
				e.dispatch(ctx, next, false, nil, nil, nil, nil, nil, nil, "", "", sloNotice, "")
			}
			// A still-firing rule sends no repeat notification, so re-check auto-rollback each tick for a new bad deploy.
			// Gated on an existing autoRollbackTracker entry to skip a store round trip for other rules.
			// A rule a worker set firing still owes web its first check once web loops too.
			if r.Kind == KindCrashloop && e.autoRollback != nil && r.ResourceID != DefaultRuleResource && e.tracker.webCrashlooping(r, now) &&
				(e.autoRollbackTracker.armed(next.ResourceID) || e.tracker.workerCrashlooping(r, now)) {
				e.sendRollbackWarning(ctx, next, MaybeAutoRollback(ctx, e.autoRollback, e.autoRollbackNudger, e.autoRollbackTracker, next.ResourceID, e.logger))
			}
			// Same as the crashloop check above, for SLO-burn rules.
			if r.Kind == KindSLOBurn && e.sloAutoRollback != nil && e.sloAutoRollbackTracker.armed(next.ResourceID) {
				e.sendRollbackWarning(ctx, next, MaybeAutoRollbackOnSLOBurn(ctx, e.sloAutoRollback, e.sloAutoRollbackHistory, e.sloAutoRollbackNudger, e.sloAutoRollbackTracker, next, sloNotice, e.logger))
			}
		}
	}

	return errors.Join(errs...)
}

// sloEscalated records severity as the last one seen for rule id and reports
// whether it just rose from a non-critical level to critical. A rule seen for
// the first time (for example after a restart) is recorded without escalating.
func (e *Engine) sloEscalated(id, severity string) bool {
	e.sloMu.Lock()
	defer e.sloMu.Unlock()
	prev, seen := e.sloSeverity[id]
	e.sloSeverity[id] = severity
	return seen && prev != SeverityCritical && severity == SeverityCritical
}

func (e *Engine) sloForget(id string) {
	e.sloMu.Lock()
	defer e.sloMu.Unlock()
	delete(e.sloSeverity, id)
}

// dispatch logs send failures rather than returning them, so one failed notification never stops other rules.
func (e *Engine) dispatch(ctx context.Context, r Rule, resolved bool, certNotices, patchNotices, diskSpaceNotices, resourceUsageNotices, domainHealthNotices, nodeNotices []string, taskFailureNotice, backupMissingNotice, sloNotice, versionSkewNotice string) {
	// r.Enabled is already resolved against its attached channel
	// (scanRule): a disabled channel silences the rule the same way
	// DeployDispatcher.Dispatch skips a target with a disabled channel.
	if !r.Enabled {
		if e.noise != nil {
			e.noise.RecordSkipped(ctx, r, resolved, time.Now())
		}
		return
	}

	ev := e.buildEvent(r, resolved, certNotices, patchNotices, diskSpaceNotices, resourceUsageNotices, domainHealthNotices, nodeNotices, taskFailureNotice, backupMissingNotice, sloNotice, versionSkewNotice)
	if e.noise == nil {
		e.enrichEvent(ctx, &ev)
		_ = e.sendEvent(ctx, ev)
		return
	}
	// A rule that watches every app is enriched once it is known which app the notice is about.
	if len(r.firing) == 0 {
		e.enrichEvent(ctx, &ev)
	}
	e.noise.Route(ctx, ev, time.Now(), e.sendEvent)
}

// enrichEvent adds the log lines and recent changes of the app a firing event is about.
// A resolved event only gets the link to the app's alerts.
func (e *Engine) enrichEvent(ctx context.Context, ev *Event) {
	if ev.Resolved {
		if app, ok := strings.CutPrefix(ev.Rule.target(), "service:"); ok && app != "" && e.changesLink != nil {
			ev.AlertsLink = e.changesLink(app)
		}
		return
	}
	if ev.Rule.Kind == KindCrashloop || ev.Rule.Kind == KindOOMKilled {
		ev.LogLines = e.fetchRecentLogLines(ctx, ev.Rule.target())
	}
	e.attachChanges(ctx, ev)
	e.attachAppContext(ctx, ev)
}

// buildEvent puts what the evaluation found into an event. It reads nothing, so it is cheap on every tick.
func (e *Engine) buildEvent(r Rule, resolved bool, certNotices, patchNotices, diskSpaceNotices, resourceUsageNotices, domainHealthNotices, nodeNotices []string, taskFailureNotice, backupMissingNotice, sloNotice, versionSkewNotice string) Event {
	ev := Event{Rule: r, Resolved: resolved}
	if (r.Kind == KindCertExpiry || r.Kind == KindCertExpiring || r.Kind == KindCertRenewalStalled || r.Kind == KindParkedDomainCertExpiry) && !resolved {
		ev.CertNotices = certNotices
		if r.Kind == KindCertExpiry {
			ev.CertFacts, ev.CertBaseURL = e.takeCertFacts(r.ID), e.certPolicy.BaseURL
		}
	}
	if r.Kind == KindPatchStatus && !resolved {
		ev.PatchNotices = patchNotices
	}
	if r.Kind == KindNodeDiskSpace && !resolved {
		ev.DiskSpaceNotices = diskSpaceNotices
	}
	if r.Kind == KindNodeOffline && !resolved {
		ev.NodeOfflineNotices = nodeNotices
	}
	if r.Kind == KindNodeCertExpiring && !resolved {
		ev.NodeCertNotices = nodeNotices
	}
	if (r.Kind == KindNodeResourceUsage || r.Kind == KindNodeCPU || r.Kind == KindNodeMemory || r.Kind == KindCPUPressure) && !resolved {
		ev.ResourceUsageNotices = resourceUsageNotices
	}
	if (r.Kind == KindScheduledTaskFailure || r.Kind == KindScheduledTaskMissed || r.Kind == KindScheduledTaskRunningLong) && !resolved {
		ev.TaskFailureNotice = taskFailureNotice
	}
	if (r.Kind == KindDomainHealth || r.Kind == KindDomainNotResolving || r.Kind == KindDomainTrafficDrop) && !resolved {
		ev.DomainHealthNotices = domainHealthNotices
	}
	if (r.Kind == KindBackupMissing || IsDatabaseKind(r.Kind) || IsDatabaseHealthKind(r.Kind) || r.Kind == KindControlPlaneBackupStale || r.Kind == KindLogArchiveStale || r.Kind == KindExportBehind || r.Kind == KindBackupCopyBehind || r.Kind == KindBackupSizeAnomaly || r.Kind == KindReplicaLag || r.Kind == KindBackupDuration || r.Kind == KindCostAnomaly || r.Kind == KindBackupUnprotected || r.Kind == KindDeployDurationRegression || r.Kind == KindRegistryRefreshFailing || r.Kind == KindDNSCredentialFailing || r.Kind == KindRestoreDrillFailed || r.Kind == KindReconcilerLagging || r.Kind == KindAuditChainBroken || r.Kind == KindSecretRefFailing || r.Kind == KindSecretExpiring || r.Kind == KindCertWriteFailing || r.Kind == KindCertServedMismatch || r.Kind == KindDeployFailed || r.Kind == KindMonitorDown || r.Kind == KindMonitorUnknown || r.Kind == KindVolumeUsage || r.Kind == KindAppUnhealthy || r.Kind == KindAdvisoryMatch || r.Kind == KindVulnNewCritical || r.Kind == KindQueryWatch || r.Kind == KindMeshLinkDown || r.Kind == KindCrashloop || IsQueueKind(r.Kind) || IsDefaultRule(r)) && !resolved {
		ev.BackupMissingNotice = backupMissingNotice
	}
	if r.Kind == KindVersionSkew && !resolved {
		ev.VersionSkewNotice = versionSkewNotice
	}
	if r.Kind == KindBudgetThreshold && !resolved {
		ev.BudgetNotices = nodeNotices
	}

	if r.Kind == KindSLOBurn && !resolved {
		ev.SLONotice = sloNotice
	}
	if (r.Kind == KindLogPattern || r.Kind == KindLogLevelRate) && !resolved {
		ev.LogNotice, ev.LogLines = e.logRule.take(r.ID)
	}

	return ev
}

func (e *Engine) attachChanges(ctx context.Context, ev *Event) {
	if e.changes == nil {
		return
	}
	app, ok := strings.CutPrefix(ev.Rule.target(), "service:")
	if !ok || app == "" {
		return
	}
	res := e.changes.Collect(ctx, app, time.Now())
	ev.Changes = &res
	if e.changesLink != nil {
		ev.ChangesLink = e.changesLink(app)
		ev.LogsLink, ev.DeployLink = alertLinks(ev.ChangesLink, res)
	}
	ev.muteApp, ev.muteRuleID = app, ev.Rule.ID
}

// SetActionLinks turns on the signed Mute 1 hour line in firing app alerts.
func (e *Engine) SetActionLinks(l *ActionLinks) { e.actionLinks = l }

// sendEvent delivers ev and records each channel delivery. The returned error covers only the rule's
// own delivery or planning, so a routed channel never blocks the rule's history or resolved notice.
func (e *Engine) sendEvent(ctx context.Context, ev Event) error {
	r := ev.Rule
	hasOwn := hasOwnDestination(r)
	routed, routeErr := e.routedRules(ctx, ev)
	if routeErr != nil {
		e.logger.Error("alerting: alert routing failed", slog.String("rule_id", r.ID), slog.String("error", routeErr.Error()))
	}
	var errs []error
	switch {
	case hasOwn:
		errs = append(errs, e.deliverTo(ctx, ev))
	case len(routed) > 0:
	case strings.HasPrefix(r.ID, defaultRulePrefix):
		return routeErr // seeded rule with no destination: in-app only: the noise router records history for the inbox
	default:
		errs = append(errs, e.deliverTo(ctx, ev))
	}
	if !hasOwn {
		errs = append(errs, routeErr)
	}
	var sendErrs []error
	delivered := false
	for _, target := range routed {
		out := ev
		out.Rule = target
		if e.noise != nil {
			if err := e.noise.allowRoute(ctx, target, ev.Resolved, e.now()); err != nil {
				if ev.released == "" || !e.noise.heldAgain(r.ID, target.ChannelID, err) {
					recordDelivery(ctx, e.rules, e.logger, target.ChannelID, triggerAlertHeld, err)
				}
				if ev.released != "" {
					sendErrs = append(sendErrs, err)
				}
				continue
			}
		}
		if err := e.deliverTo(ctx, out); err != nil {
			sendErrs = append(sendErrs, err)
		} else {
			delivered = true
		}
	}
	// With no destination of its own, an alert that reached nobody must fail so it is retried.
	if !hasOwn && !delivered {
		errs = append(errs, sendErrs...)
	}
	err := errors.Join(errs...)
	if err != nil && delivered {
		return &partialDeliveryError{err}
	}
	return err
}

// partialDeliveryError is a failed send that at least one routed channel did take.
type partialDeliveryError struct{ error }

func (p *partialDeliveryError) Unwrap() error { return p.error }

func deliveryTrigger(ev Event) string {
	if ev.Resolved {
		return "alert-resolved"
	}
	return "alert-fired"
}

// deliverTo sends ev to the destination on its rule.
func (e *Engine) deliverTo(ctx context.Context, ev Event) error {
	r := ev.Rule
	started := time.Now()
	sendErr := e.revealRuleTarget(ctx, &r)
	if sendErr == nil {
		if r.NotifyKind == NotifyWebpush {
			ctx = WithPushAudience(ctx, withChannelProject(ctx, e.rules, r.ChannelID, resolvePushAudience(ctx, e.domainApps, r.subjectResource())))
			ctx = resolvePushApp(ctx, e.domainApps, r.subjectResource())
		}
		if ts, ok := e.rules.(channelTemplateSource); ok {
			if tpl := ts.ChannelMessageTemplate(ctx, r.ChannelID); tpl != "" {
				ev.CustomText = RenderMessageTemplate(tpl, alertTemplateVars(ev))
			}
		}
		// Minted per channel so each message carries its own single-use link, and only chat kinds get one.
		if ev.muteApp != "" && IsChatKind(r.NotifyKind) {
			ev.MuteLine = e.actionLinks.MuteLine(ctx, ev.muteApp, ev.muteRuleID)
		}
		sendErr = e.newNotifier(r).Notify(ctx, ev)
	}
	if sendErr != nil {
		e.logger.Error("alerting: notification failed",
			slog.String("rule_id", r.ID), slog.String("resource_id", r.ResourceID),
			slog.Bool("resolved", ev.Resolved), slog.String("error", RedactDeliveryError(sendErr.Error())))
	}

	recordTimedDelivery(ctx, e.rules, e.logger, r.ChannelID, deliveryTrigger(ev), sendErr, time.Since(started))
	return sendErr
}

// channelTargetRevealer is the optional RuleStore surface that decrypts
// a sealed channel's destination at send time.
type channelTargetRevealer interface {
	RevealChannelTarget(ctx context.Context, channelID string, kind NotifyKind, target string) (string, error)
}

func (e *Engine) revealRuleTarget(ctx context.Context, r *Rule) error {
	if rv, ok := e.rules.(channelTargetRevealer); ok {
		target, err := rv.RevealChannelTarget(ctx, r.ChannelID, r.NotifyKind, r.NotifyURL)
		if err != nil {
			return err
		}
		r.NotifyURL = target
	}
	if IsMaskedNotifyTarget(r.NotifyURL) && r.NotifyKind != NotifyEmail {
		return ErrChannelSecretNotRevealed
	}
	return nil
}

// A query failure returns nil and is logged: a firing notification without log lines still beats none.
func (e *Engine) fetchRecentLogLines(ctx context.Context, resourceID string) []string {
	if e.logs == nil {
		return nil
	}
	now := time.Now()
	entries, err := e.logs.QueryLogs(ctx, resourceID, now.Add(-crashloopLogLookback), now, "")
	if err != nil {
		e.logger.Error("alerting: fetch crashloop log lines failed",
			slog.String("resource_id", resourceID), slog.String("error", err.Error()))
		return nil
	}

	if len(entries) > crashloopLogLines {
		entries = entries[len(entries)-crashloopLogLines:]
	}
	lines := make([]string, len(entries))
	for i, entry := range entries {
		lines[i] = entry.Message
	}
	return lines
}

// Run calls Tick on interval until ctx is done, matching the shape of
// every other periodic loop in this codebase
// (telemetry.Collector.Run, cmd/levelrail's retention sweeps).
func (e *Engine) Run(ctx context.Context, interval time.Duration) error {
	loop := footprint.Track("alerting evaluation", interval)
	defer loop.Active()()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if e.noise != nil {
				flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
				e.noise.FlushAll(flushCtx, time.Now(), e.sendEvent)
				cancel()
			}
			return ctx.Err()
		case <-ticker.C:
			e.runTick(ctx, loop)
		}
	}
}

// runTick skips a tick that lost the race with cancellation and never logs
// errors caused by shutdown, so a stopping process stays quiet.
func (e *Engine) runTick(ctx context.Context, loop *footprint.Loop) {
	if ctx.Err() != nil {
		return
	}
	start := time.Now()
	err := e.Tick(ctx)
	loop.Observe(start, err)
	if err != nil && ctx.Err() == nil {
		e.logger.Warn("alerting: evaluation tick had errors", slog.String("error", err.Error()))
	}
}

func certRuleWindows(rules []Rule, fallback time.Duration) []time.Duration {
	var out []time.Duration
	for _, r := range rules {
		if r.Kind != KindCertExpiry {
			continue
		}
		w := r.ForDuration
		if w <= 0 {
			w = fallback
		}
		out = append(out, w)
	}
	return out
}
