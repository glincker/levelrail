package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAttentionBackupGrace = "APP_ATTENTION_BACKUP_GRACE" //nolint:gosec // env var name

	attentionBackupLookback = 20
)

type attentionFeedResponse struct {
	Items []attention.Item `json:"items"`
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
	writeJSON(w, http.StatusOK, attentionFeedResponse{Items: rt.attentionFeedItems(r, abilities, time.Now())})
}

// attentionFeedItems gathers every store-backed attention source for the caller.
func (rt *Router) attentionFeedItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	items := []attention.Item{}
	items = append(items, rt.tokenAttentionItems(r, abilities, now)...)
	items = append(items, rt.tokenGraceSweepAttentionItems(abilities)...)
	items = append(items, rt.gitCredentialAttentionItems(r, abilities, now)...)
	items = append(items, rt.databaseAttentionItems(r, abilities, now)...)
	items = append(items, rt.databaseRotationAttentionItems(r, abilities)...)
	items = append(items, rt.retentionRemovedAttentionItems(r, abilities, now)...)
	items = append(items, rt.drillFailedAttentionItems(r, abilities)...)
	items = append(items, rt.sshProvisionHostKeyAttentionItems(r, abilities)...)
	items = append(items, rt.upgradeAttentionItems(r, abilities)...)
	items = append(items, rt.inviteAttentionItems(r, abilities, now)...)
	items = append(items, rt.signInAttentionItems(r, now)...)
	items = append(items, rt.loginAnomalyItems(r, abilities, now)...)
	items = append(items, rt.tokenHygieneItems(r, abilities, now)...)
	items = append(items, rt.flaggedAccountItems(r, abilities)...)
	items = append(items, rt.dockerGuardAttentionItems(r, abilities, now)...)
	items = append(items, rt.hostPressureAttentionItems(abilities)...)
	items = append(items, rt.logBudgetAttentionItems(r, abilities)...)
	items = append(items, rt.logDrainAttentionItems(r, abilities)...)
	items = append(items, rt.baseImageAttentionItems(r, abilities)...)
	items = append(items, rt.languageVersionAttentionItems(r, abilities)...)
	items = append(items, rt.errorCauseAttentionItems(r, abilities, now)...)
	items = append(items, rt.goneImageAttentionItems(r, abilities)...)
	items = append(items, rt.upgradeScheduleAttentionItems(r, abilities)...)
	items = append(items, rt.secretRotationAttentionItems(r, abilities)...)
	items = append(items, rt.envChangeAttentionItems(r, abilities, now)...)
	items = append(items, rt.accessReviewAttentionItems(r, abilities)...)
	items = append(items, rt.resourceAdviceAttentionItems(r)...)
	items = append(items, rt.backupCoverageAttentionItems(r, abilities)...)
	items = append(items, rt.restoreProofAttentionItems(r, abilities)...)
	items = append(items, rt.rehearsalAttentionItems(r, abilities, now)...)
	items = append(items, rt.quotaAttentionItems(r, abilities)...)
	items = append(items, rt.maintenanceAttentionItems(r, abilities, now)...)
	items = append(items, rt.gitHostAttentionItems(abilities)...)
	items = append(items, rt.firewallAttentionItems(abilities)...)
	items = append(items, rt.nodeCapacityAttentionItems(r, abilities)...)
	items = append(items, rt.stackDriftAttentionItems(r, abilities)...)
	items = append(items, rt.advisoryAttentionItems(r, abilities)...)
	items = append(items, rt.interruptedDeployAttentionItems(r, abilities)...)
	items = append(items, rt.buildQueueAttentionItems(r, abilities)...)
	items = append(items, rt.functionQueueAttentionItems(r, abilities, now)...)
	items = append(items, rt.uncleanRestartAttentionItems(r.Context(), abilities, now)...)
	items = append(items, rt.restoreNeedsAttentionItems(r, abilities)...)
	items = append(items, rt.restoreScheduleAttentionItems(r, abilities)...)
	items = append(items, rt.fixitStandingAttentionItems(r, abilities)...)
	items = append(items, rt.announcementAttentionItems(r, abilities, now)...)
	items = append(items, rt.unsavedDataAttentionItems(r, abilities)...)
	items = append(items, rt.mailDeliveryAttentionItems(r, abilities, now)...)
	items = append(items, rt.mailCertAttentionItems(r, now)...)
	items = append(items, rt.scheduledTaskAttentionItems(r, abilities)...)
	items = append(items, rt.sqlScheduleAttentionItems(r)...)
	items = append(items, rt.collationAttentionItems(r, abilities)...)
	items = append(items, rt.cleanStopAttentionItems(r, abilities)...)
	items = append(items, rt.gitSourceAttentionItems(r, abilities)...)
	items = append(items, rt.appAddressAttention(r, abilities)...)
	items = append(items, rt.pathRuleAttentionItems(r, abilities)...)
	items = append(items, rt.pluginAttentionItems(r, abilities)...)
	return withoutSilenced(items, rt.activeSilences(r.Context(), now), now)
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
	}
	return items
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
	if d.BackupSchedule == "" || d.Suspended {
		return attention.Item{}, false
	}
	history, err := rt.backupHistory.ListBackupHistory(ctx, d.Name, attentionBackupLookback, nil)
	if err != nil || len(history) == 0 {
		return attention.Item{}, false
	}
	overdue, anchor, ok, err := alerting.BackupOverdue(history, d.BackupSchedule, grace, now)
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
		rt.logger.Warn("api: attention feed: list invites failed", slog.String("error", err.Error()))
		return nil
	}
	callerID, _ := rt.currentSessionUserID(r)
	admin := hasAbility(abilities, AbilityRoot)
	pending, expired := 0, 0
	for _, inv := range invites {
		if !admin && inv.CreatedBy != callerID {
			continue
		}
		if now.After(inv.ExpiresAt) {
			expired++
		} else {
			pending++
		}
	}
	if pending+expired == 0 {
		return nil
	}
	severity := attention.Info
	if expired > 0 {
		severity = attention.Warning
	}
	detail := fmt.Sprintf("%d waiting to be accepted, %d expired without being accepted", pending, expired)
	params := map[string]string{"pending": strconv.Itoa(pending), "expired": strconv.Itoa(expired)}
	return []attention.Item{feedItem(severity, attention.KindInvites, "invitations", detail, params)}
}
