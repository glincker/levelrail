package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAttentionBackupGrace = "APP_ATTENTION_BACKUP_GRACE" //nolint:gosec // env var name

	attentionBackupLookback = 20
)

type attentionFeedResponse struct {
	Items []attention.Item `json:"items"`
	// Incomplete is true when a source could not be read, so a missing item proves nothing.
	Incomplete bool `json:"incomplete"`
}

// handleAttentionFeed handles GET /api/v1/attention/feed: items from sources
// that need a store query, limited to what the caller's abilities and
// resource scope may read. Read-only and free of codes and secrets.
func (rt *Router) handleAttentionFeed(w http.ResponseWriter, r *http.Request) {
	r = rt.withReadCaller(r)
	abilities, err := rt.callerAbilities(r)
	if err != nil {
		rt.internalError(w, "api: attention feed: resolve caller abilities failed", err)
		return
	}
	items, incomplete := rt.attentionFeed(r, abilities, time.Now())
	writeJSON(w, http.StatusOK, attentionFeedResponse{Items: items, Incomplete: incomplete})
}

// attentionSource reads one kind of attention item; it must not depend on another source having run.
type attentionSource func(r *http.Request) []attention.Item

// attentionFeedItems is attentionFeed for callers that only show items.
func (rt *Router) attentionFeedItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	items, _ := rt.attentionFeed(r, abilities, now)
	return items
}

// attentionFeed returns the caller's items, reused per caller scope for a few seconds.
// Silences are applied on every call, so a new one takes effect at once.
func (rt *Router) attentionFeed(r *http.Request, abilities []string, now time.Time) (items []attention.Item, incomplete bool) {
	compute := func() ([]attention.Item, bool) {
		// The counter is shared, so another request's failure can also mark this one: it errs toward incomplete.
		before := rt.attentionReadFailures.Load()
		found := rt.computeAttentionItems(r, abilities, now)
		return found, rt.attentionReadFailures.Load() != before
	}
	ttl := rt.attentionCacheTTL(r.Context())
	var scope [32]byte
	cacheable := false
	if ttl > 0 {
		scope, cacheable = rt.attentionScopeKey(r, abilities)
	}
	if cacheable {
		items, incomplete = cachedAttention(r, attentionCacheKey{router: rt, scope: scope}, ttl, compute)
	} else {
		items, incomplete = compute()
	}
	var silences []store.Silence
	if rt.attentionPresence(r.Context()).any("silences") {
		silences = rt.activeSilences(r.Context(), now)
	}
	return withoutSilenced(items, silences, now), incomplete
}

// computeAttentionItems gathers every store-backed attention source for the caller.
func (rt *Router) computeAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	r = r.WithContext(withBackupHealthMemo(r.Context()))
	has := rt.attentionPresence(r.Context())
	sources := []attentionSource{
		func(r *http.Request) []attention.Item { return rt.tokenAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.tokenGraceSweepAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.gitCredentialAttentionItems(r, abilities, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.registryLoginAttentionItems(r, abilities, now) }, "registry_credentials"),
		func(r *http.Request) []attention.Item { return rt.databaseAttentionItems(r, abilities, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.volumeBackupAttentionItems(r, abilities, now) }, "service_volume_backups"),
		func(r *http.Request) []attention.Item { return rt.databaseRotationAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.retentionRemovedAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.cloudTokenAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.drillFailedAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.sshProvisionHostKeyAttentionItems(r, abilities) }, "ssh_node_provisions"),
		func(r *http.Request) []attention.Item { return rt.upgradeAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.inviteAttentionItems(r, abilities, now) }, "invites", "team_invites"),
		has.when(func(r *http.Request) []attention.Item { return rt.signInAttentionItems(r, now) }, "login_code_challenges", "login_approvals"),
		func(r *http.Request) []attention.Item { return rt.loginAnomalyItems(r, abilities, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.tokenHygieneItems(r, abilities, now) }, "token_hygiene_notices"),
		func(r *http.Request) []attention.Item { return rt.flaggedAccountItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.dockerGuardAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.hostPressureAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.logBudgetAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.logDrainAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.baseImageAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.languageVersionAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.errorCauseAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.goneImageAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.upgradeScheduleAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.dockerDownAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.selfUpgradeAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.nodeDrainAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.serverLossAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.databaseCopyAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.secretRotationAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.envChangeAttentionItems(r, abilities, now) }, "env_changes"),
		func(r *http.Request) []attention.Item { return rt.accessReviewAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.resourceAdviceAttentionItems(r) },
		func(r *http.Request) []attention.Item { return rt.backupCoverageAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.restoreProofAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.rehearsalAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item {
			// Default quotas apply without a stored row.
			if !has.any("resource_quotas") && rt.quotaDefaults(r.Context()).Unlimited() {
				return nil
			}
			return rt.quotaAttentionItems(r, abilities)
		},
		func(r *http.Request) []attention.Item { return rt.maintenanceAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.gitHostAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.firewallAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.nodeCapacityAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.nodeHardwareAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.kernelAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.diskRisingAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.storagePoolAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.applianceAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.networkDeviceAttentionItems(r, abilities, now) }, "network_devices"),
		has.when(func(r *http.Request) []attention.Item { return rt.assetWarrantyAttentionItems(r, abilities, now) }, "asset_records"),
		func(r *http.Request) []attention.Item { return rt.wellKnownExpiryAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.nodeOSEOLAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.nodeRebootAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.scheduledDeployAttentionItems(r, abilities) }, "scheduled_deploys"),
		has.when(func(r *http.Request) []attention.Item { return rt.scheduleFailingAttentionItems(r, abilities) }, "app_schedules", "app_rebuild_schedules", "app_restart_schedule"),
		has.when(func(r *http.Request) []attention.Item { return rt.imageUpdateAttentionItems(r, abilities) }, "image_auto_updates"),
		func(r *http.Request) []attention.Item { return rt.walShipAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.statusWebhookAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.policyExceptionAttentionItems(r, now) }, "policy_exceptions"),
		has.when(func(r *http.Request) []attention.Item { return rt.projectDrillAttentionItems(r, now) }, "project_drills", "project_drill_schedules"),
		func(r *http.Request) []attention.Item { return rt.forgeStatusAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.autoscaleAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.smokeAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.autoRollbackAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.stackApplyAttentionItems(r, abilities) }, "stacks"),
		has.when(func(r *http.Request) []attention.Item { return rt.stackDriftAttentionItems(r, abilities) }, "stacks"),
		func(r *http.Request) []attention.Item { return rt.advisoryAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.interruptedDeployAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.buildQueueAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.functionQueueAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.uncleanRestartAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.restoreNeedsAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.restoreScheduleAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.fixitStandingAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.announcementAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.unsavedDataAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.mailDeliveryAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.mailCertAttentionItems(r, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.scheduledTaskAttentionItems(r, abilities) }, "scheduled_tasks"),
		has.when(func(r *http.Request) []attention.Item { return rt.sqlScheduleAttentionItems(r) }, "database_sql_schedules"),
		func(r *http.Request) []attention.Item { return rt.collationAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.cleanStopAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.gitSourceAttentionItems(r, abilities) }, "service_git_sources"),
		func(r *http.Request) []attention.Item { return rt.appAddressAttention(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.pathRuleAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.domainCertAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.tunnelAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.notificationChannelAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.backupTargetAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.pipelineApprovalAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.pluginAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.composeBackupAttentionItems(r, abilities) }, "compose_service_backups"),
		has.when(func(r *http.Request) []attention.Item { return rt.externalBackupAttentionItems(r, abilities, now) }, "external_database_backups"),
		has.when(func(r *http.Request) []attention.Item { return rt.logArchiveAttentionItems(r, abilities) }, "log_archive_policies"),
		func(r *http.Request) []attention.Item { return rt.standbyAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.mailBackupAttentionItems(r, abilities) }, "mail_backup_schedules"),
		has.when(func(r *http.Request) []attention.Item { return rt.majorUpgradeAttentionItems(r, abilities) }, "database_major_upgrades"),
		func(r *http.Request) []attention.Item { return rt.eventWebhookAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.webhookRejectedAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.iacExportDriftAttentionItems(r, abilities) }, "iac_export_targets"),
		has.when(func(r *http.Request) []attention.Item { return rt.stackSyncAttentionItems(r, abilities) }, "stacks"),
		has.when(func(r *http.Request) []attention.Item { return rt.stackApprovalAttentionItems(r, abilities, now) }, "stacks"),
		func(r *http.Request) []attention.Item { return rt.pipelineFailureAttentionItems(r, abilities, now) },
		func(r *http.Request) []attention.Item { return rt.publishLockAttentionItems(r, abilities, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.externalAppAttentionItems(r, abilities) }, "external_apps"),
		func(r *http.Request) []attention.Item { return rt.patchBatchAttentionItems(r, abilities) },
		has.when(func(r *http.Request) []attention.Item { return rt.patchWindowAttentionItems(r, abilities, now) }, "patch_windows"),
		func(r *http.Request) []attention.Item { return rt.deviceConfigAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.transferAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.threatAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.logPatternAttentionItems(r) },
		func(r *http.Request) []attention.Item { return rt.providerOutageAttentionItems(r) },
		has.when(func(r *http.Request) []attention.Item { return rt.nodeBaselineAttentionItems(r, abilities) }, "node_baselines"),
		func(r *http.Request) []attention.Item { return rt.diskUnusedAttentionItems(r, abilities, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.webhookSilentAttentionItems(r, abilities, now) }, "service_git_sources"),
		has.when(func(r *http.Request) []attention.Item { return rt.lbBackendAttentionItems(r, abilities) }, "service_load_balancers"),
		func(r *http.Request) []attention.Item { return rt.redisMemoryAttentionItems(r, abilities, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.pausedBackupAttentionItems(r, abilities, now) }, "desired_databases", "service_volume_backups", "compose_service_backups"),
		has.when(func(r *http.Request) []attention.Item { return rt.pausedMonitorAttentionItems(r, abilities, now) }, "monitors"),
		has.when(func(r *http.Request) []attention.Item { return rt.blockedMonitorAttentionItems(r, abilities) }, "monitors"),
		has.when(func(r *http.Request) []attention.Item { return rt.disabledTaskAttentionItems(r, abilities, now) }, "scheduled_tasks"),
		has.when(func(r *http.Request) []attention.Item { return rt.sleepScheduleAttentionItems(r, abilities) }, "sleep_schedules"),
		has.when(func(r *http.Request) []attention.Item { return rt.composeUpdateAttentionItems(r, abilities) }, "compose_update_policies"),
		has.when(func(r *http.Request) []attention.Item { return rt.bucketWebhookAttentionItems(r, abilities) }, "bucket_webhooks"),
		has.when(func(r *http.Request) []attention.Item { return rt.autoPromoteAttentionItems(r, abilities) }, "app_auto_promote"),
		has.when(func(r *http.Request) []attention.Item { return rt.bucketExpiryAttentionItems(r, abilities) }, "bucket_lifecycle_rules"),
		has.when(func(r *http.Request) []attention.Item { return rt.pipelineSyncAttentionItems(r, abilities) }, "pipeline_sync"),
		func(r *http.Request) []attention.Item { return rt.ddnsAttentionItems(r, abilities) },
		func(r *http.Request) []attention.Item { return rt.restoreFailedAttentionItems(r, abilities, has, now) },
		has.when(func(r *http.Request) []attention.Item { return rt.reclaimLimitAttentionItems(r, abilities) }, "squeeze_limits"),
		has.when(func(r *http.Request) []attention.Item { return rt.sandboxExpiryAttentionItems(r, abilities, now) }, "sandboxes"),
		has.when(func(r *http.Request) []attention.Item { return rt.webhookInboxAttentionItems(r, abilities, now) }, "webhook_inbox_deliveries"),
		has.when(func(r *http.Request) []attention.Item { return rt.stagedParamsAttentionItems(r, abilities, now) }, "desired_databases"),
	}
	limit := rt.bulkLimit(r.Context(), runtimesettings.KeyDashboardCloudConcurrency)
	return gatherAttention(r, limit, sources)
}

// attentionPresence says which feature tables hold rows. An unknown table or a failed probe counts as present.
type attentionPresence map[string]bool

func (rt *Router) attentionPresence(ctx context.Context) attentionPresence {
	probe, ok := rt.apps.(interface {
		AttentionTablesWithRows(ctx context.Context) (map[string]bool, error)
	})
	if !ok {
		return nil
	}
	found, err := probe.AttentionTablesWithRows(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: probe tables failed", slog.String("error", err.Error()))
		return nil
	}
	return found
}

func (p attentionPresence) any(tables ...string) bool {
	for _, t := range tables {
		if found, known := p[t]; found || !known {
			return true
		}
	}
	return false
}

// when skips source, and its queries, while every one of its tables is empty.
func (p attentionPresence) when(source attentionSource, tables ...string) attentionSource {
	if p.any(tables...) {
		return source
	}
	return func(*http.Request) []attention.Item { return nil }
}

// gatherAttention runs at most limit sources at once and joins their items in source order.
// A panic is raised again on the caller, where the server's recovery can see it.
func gatherAttention(r *http.Request, limit int, sources []attentionSource) []attention.Item {
	results := make([][]attention.Item, len(sources))
	sem := make(chan struct{}, max(limit, 1))
	var (
		wg       sync.WaitGroup
		once     sync.Once
		panicked any
	)
	for i, source := range sources {
		sem <- struct{}{}
		wg.Add(1)
		go func(i int, source attentionSource, r *http.Request) {
			defer func() {
				if p := recover(); p != nil {
					once.Do(func() { panicked = p })
				}
				<-sem
				wg.Done()
			}()
			results[i] = source(r)
		}(i, source, r.WithContext(r.Context()))
	}
	wg.Wait()
	if panicked != nil {
		panic(panicked)
	}
	items := []attention.Item{}
	for _, part := range results {
		items = append(items, part...)
	}
	return items
}

func feedItem(severity, kind, subject, detail string, params map[string]string) attention.Item {
	it := attention.NewItem(severity, kind, subject, detail)
	it.Params = params
	return it
}

func (rt *Router) databaseAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list databases failed", slog.String("error", err.Error()))
		return nil
	}
	dbs = rt.withoutPendingDatabases(ctx, dbs)
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	imports := rt.dataImportsByName(ctx)
	dismissed := rt.attentionDismissals(r)
	copyWindow := copyFailureWindow()
	grace := envDuration(envAttentionBackupGrace, alerting.DefaultBackupMissingGracePeriod)
	var items []attention.Item
	for _, d := range dbs {
		if !canSee(d.Name) {
			continue
		}
		if imp, ok := imports[d.Name]; ok {
			var lastRestore time.Time
			if imp.Status == store.DataImportFailed {
				lastRestore = rt.latestSuccessfulRestore(ctx, d.Name)
			}
			if it, ok := dataCopyAttentionItem(d.Name, imp, now, copyWindow, lastRestore); ok && !dismissed[it.ID] {
				items = append(items, it)
			}
		}
		if it, ok := rt.backupOverdueItem(ctx, d, grace, now); ok {
			items = append(items, it)
		}
		if it, ok := rt.backupVerifyFailedItem(ctx, d.Name); ok {
			items = append(items, it)
		}
	}
	return items
}

// backupVerifyFailedItem looks only at the newest successful backup, so a later good one clears it.
func (rt *Router) backupVerifyFailedItem(ctx context.Context, name string) (attention.Item, bool) {
	history, err := rt.backupHistory.ListBackupHistory(ctx, name, attentionBackupLookback, nil)
	if err != nil {
		rt.logger.Warn("api: attention feed: list backup history failed", slog.String("database", name), slog.String("error", err.Error()))
		return attention.Item{}, false
	}
	for _, h := range history {
		if h.Status != store.BackupStatusSucceeded {
			continue
		}
		checks, err := rt.backupVerifications.ListBackupVerifications(ctx, h.ID, 1)
		if err != nil {
			rt.logger.Warn("api: attention feed: list backup verifications failed", slog.String("database", name), slog.String("error", err.Error()))
			return attention.Item{}, false
		}
		if len(checks) == 0 || checks[0].Status != store.BackupVerificationStatusFailed {
			return attention.Item{}, false
		}
		reason := checks[0].Error
		if reason == "" {
			reason = "the stored backup did not match what was written"
		}
		detail := reason + "; run a new backup, then verify it"
		return feedItem(attention.Warning, attention.KindBackupVerifyFailed, name, detail, map[string]string{"since": checks[0].StartedAt, "database": name, "history_id": h.ID}), true
	}
	return attention.Item{}, false
}

func (rt *Router) dataImportsByName(ctx context.Context) map[string]store.DatabaseDataImport {
	rows, err := rt.dataImports.ListDatabaseDataImports(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list data copies failed", slog.String("error", err.Error()))
		return nil
	}
	out := make(map[string]store.DatabaseDataImport, len(rows))
	for _, row := range rows {
		out[row.DatabaseName] = row
	}
	return out
}

func (rt *Router) backupOverdueItem(ctx context.Context, d store.DesiredDatabase, grace time.Duration, now time.Time) (attention.Item, bool) {
	if d.BackupSchedule == "" || d.BackupPaused || d.Suspended {
		return attention.Item{}, false
	}
	history, err := rt.backupHistory.ListBackupHistory(ctx, d.Name, attentionBackupLookback, nil)
	if err != nil {
		rt.logger.Warn("api: attention feed: list backup history failed", slog.String("database", d.Name), slog.String("error", err.Error()))
		return attention.Item{}, false
	}
	if len(history) == 0 {
		return attention.Item{}, false
	}
	overdue, anchor, ok, err := alerting.BackupOverdue(history, d.BackupSchedule, d.BackupTimezone, grace, now)
	if err != nil || !overdue {
		return attention.Item{}, false
	}
	detail := "no successful backup since " + anchor.UTC().Format(time.RFC3339) + ", later than its schedule expects"
	if !ok {
		detail = "every recent backup attempt failed, the oldest was " + anchor.UTC().Format(time.RFC3339)
	}
	return feedItem(attention.Warning, attention.KindBackupOverdue, d.Name, detail, map[string]string{"since": anchor.UTC().Format(time.RFC3339)}), true
}

func (rt *Router) inviteAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	if !hasAbility(abilities, AbilityRead) {
		return nil
	}
	invites, err := rt.invites.ListPendingInvites(r.Context())
	if err != nil {
		// team invites are a separate store read and still count
		rt.logger.Warn("api: attention feed: list invites failed", slog.String("error", err.Error()))
		invites = nil
	}
	callerID, _ := rt.currentSessionUserID(r)
	admin := rt.isInstanceAdmin(r, abilities)
	pending, expired := 0, 0
	for _, inv := range invites {
		if !admin && (callerID == "" || inv.CreatedBy != callerID) {
			continue
		}
		if now.After(inv.ExpiresAt) {
			expired++
		} else {
			pending++
		}
	}
	instance := pending + expired
	teamPending, teamExpired := rt.teamInviteCounts(r, now)
	pending, expired = pending+teamPending, expired+teamExpired
	if pending+expired == 0 {
		return nil
	}
	severity := attention.Info
	if expired > 0 {
		severity = attention.Warning
	}
	detail := fmt.Sprintf("%d waiting to be accepted, %d expired without being accepted", pending, expired)
	params := map[string]string{"pending": strconv.Itoa(pending), "expired": strconv.Itoa(expired)}
	if teamPending+teamExpired > 0 {
		params["team"] = strconv.Itoa(teamPending + teamExpired)
	}
	it := feedItem(severity, attention.KindInvites, "invitations", detail, params)
	if instance == 0 {
		it = attention.ForTeamInvites(it)
	}
	return []attention.Item{it}
}
