package alerting

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// Kind distinguishes what a Rule evaluates.
type Kind string

// Kinds other than threshold and crashloop ignore the threshold fields and watch platform-wide or backup-schedule resources.
// For most of them ResourceID is only a display label.
const (
	KindThreshold            Kind = "threshold"
	KindCrashloop            Kind = "crashloop"
	KindCertExpiry           Kind = "cert_expiry"
	KindPatchStatus          Kind = "patch_status"
	KindScheduledTaskFailure Kind = "scheduled_task_failure"
	// KindScheduledTaskMissed and KindScheduledTaskRunningLong watch one
	// job's schedule health: skipped occurrences and a run in flight past
	// its warning threshold (scheduled_task_health.go).
	KindScheduledTaskMissed      Kind = "scheduled_task_missed"
	KindScheduledTaskRunningLong Kind = "scheduled_task_running_long"
	KindNodeDiskSpace            Kind = "node_disk_space"
	// KindNodeHostGuardrail is registered for rules that watch per-node disk, inode, memory and swap guardrails.
	KindNodeHostGuardrail Kind = "node_host_guardrail"
	KindNodeResourceUsage Kind = "node_resource_usage"
	// KindNodeCPU and KindNodeMemory fire once a node stays over its CPU or memory percent for the sustained interval count.
	KindNodeCPU       Kind = "node_cpu"
	KindNodeMemory    Kind = "node_memory"
	KindDomainHealth  Kind = "domain_health"
	KindBackupMissing Kind = "backup_missing"

	// KindControlPlaneBackupStale is platform-wide: it watches the newest control plane snapshot's age.
	KindControlPlaneBackupStale Kind = "control_plane_backup_stale"
	KindNodeOffline             Kind = "node_offline"

	// KindMeshLinkDown is platform-wide: it fires while the private link between two servers stays down (mesh_link.go).
	KindMeshLinkDown Kind = "mesh_link_down"

	// KindNodeCertExpiring is platform-wide: it fires while any node's agent
	// certificate is close to expiry or expired (node_cert_expiring.go).
	KindNodeCertExpiring Kind = "node_cert_expiring"

	// KindLogArchiveStale is platform-wide: it fires when a log archive policy fails or stops succeeding.
	KindLogArchiveStale Kind = "log_archive_stale"
	// KindExportBehind is platform-wide: it fires when an export destination (audit or log sink) keeps failing.
	KindExportBehind Kind = "export_behind"
	// KindBackupCopyBehind is platform-wide: it fires while a backup has not reached the second destination within its lag limit.
	KindBackupCopyBehind Kind = "backup_copy_behind"
	// KindBackupSizeAnomaly is platform-wide: it fires when the newest successful backup is far smaller than the ones before it.
	KindBackupSizeAnomaly Kind = "backup_size_anomaly"
	// KindCostAnomaly is platform-wide: it fires when an app or the total costs far more today than its trailing baseline.
	KindCostAnomaly Kind = "cost_anomaly"
	// KindBackupUnprotected is platform-wide: it fires while a database or app volume has no backup schedule or never ran a backup.
	KindBackupUnprotected Kind = "backup_unprotected"
	// KindRegistryRefreshFailing is platform-wide: it fires while a cloud registry credential cannot refresh.
	KindRegistryRefreshFailing Kind = "registry_refresh_failing"
	// KindDNSCredentialFailing is platform-wide: it fires while a stored DNS provider credential is revoked or lacks zone rights.
	KindDNSCredentialFailing Kind = "dns_credential_failing" //nolint:gosec // a rule kind name, not a credential
	// KindRestoreDrillFailed is platform-wide: it fires while a resource's latest restore drill is failed.
	KindRestoreDrillFailed Kind = "restore_drill_failed"

	// KindReconcilerLagging is platform-wide: it fires while a reconciler has a desired change unobserved past the lag warning.
	KindReconcilerLagging Kind = "reconciler_lagging"

	// KindAuditChainBroken is platform-wide: it fires while the newest scheduled audit chain verification found a break.
	KindAuditChainBroken Kind = "audit_chain_broken"

	// KindSecretRefFailing is platform-wide: it fires while an app env reference to an external secret store does not resolve.
	KindSecretRefFailing Kind = "secret_ref_failing" //nolint:gosec // a rule kind name, not a credential
	// KindSecretExpiring is platform-wide: it fires once per secret per warning tier as an app secret nears its expiry date.
	KindSecretExpiring Kind = "secret_expiring" //nolint:gosec // a rule kind name, not a credential
	// KindCertWriteFailing is platform-wide: it fires while a certificate write to storage failed and no later write for that domain succeeded.
	KindCertWriteFailing Kind = "cert_write_failing"
	// KindCertServedMismatch is platform-wide: it fires while a routed host serves an unexpected certificate.
	KindCertServedMismatch Kind = "cert_served_mismatch"

	// KindVersionSkew is platform-wide: it fires while the running build
	// is behind the configured update channel's latest release
	// (update_settings.channel, migrations/0258_update_settings.sql).
	KindVersionSkew Kind = "version_skew"

	// KindBudgetThreshold is platform-wide: it fires while any project or
	// team budget is at its warn level, over its limit, or forecast to
	// overrun (budget_threshold.go).
	KindBudgetThreshold Kind = "budget_threshold"

	// KindEmailDeliveryFailing is platform-wide: it fires while most recent
	// outbound emails are failing (email_delivery_failing.go).
	KindEmailDeliveryFailing Kind = "email_delivery_failing"

	// KindCleanupFailing is platform-wide: it fires while the cleanup center
	// has failed real runs in its look-back window (cleanup_failing.go).
	KindCleanupFailing Kind = "cleanup_failing"

	// KindUPSOnBattery is platform-wide: it fires while the UPS reports
	// battery power (ups_on_battery.go).
	KindUPSOnBattery Kind = "ups_on_battery"

	// KindOOMKilled is per-app: it fires when the kernel OOM-kills the app
	// RestartCountThreshold times inside RestartWindow (oom_killed.go).
	KindOOMKilled Kind = "oom_killed"
)

// Comparator is how a threshold Rule compares the latest sample value
// against its Threshold.
type Comparator string

// The four comparators a threshold Rule can use.
const (
	GreaterThan    Comparator = ">"
	LessThan       Comparator = "<"
	GreaterOrEqual Comparator = ">="
	LessOrEqual    Comparator = "<="
)

// NotifyKind selects the notification payload shape (notify.go).
type NotifyKind string

// NotifyKind payload shapes. Kinds whose NotifyURL is not a webhook URL (email, PagerDuty, Resend, Opsgenie, Webpush) are documented in notify.go.
const (
	NotifyGeneric    NotifyKind = "generic"
	NotifySlack      NotifyKind = "slack"
	NotifyDiscord    NotifyKind = "discord"
	NotifyTelegram   NotifyKind = "telegram"
	NotifyEmail      NotifyKind = "email"
	NotifyPushover   NotifyKind = "pushover"
	NotifyPagerDuty  NotifyKind = "pagerduty"
	NotifyTeams      NotifyKind = "teams"
	NotifyResend     NotifyKind = "resend"
	NotifyNtfy       NotifyKind = "ntfy"
	NotifyGotify     NotifyKind = "gotify"
	NotifyMattermost NotifyKind = "mattermost"
	NotifyLark       NotifyKind = "lark"
	NotifyRocketChat NotifyKind = "rocketchat"
	NotifyOpsgenie   NotifyKind = "opsgenie"
	NotifyWebex      NotifyKind = "webex"
	NotifyGoogleChat NotifyKind = "googlechat"
	NotifyMatrix     NotifyKind = "matrix"
	NotifyZulip      NotifyKind = "zulip"
	NotifyWebpush    NotifyKind = store.NotifyKindWebpush
)

// Rule is one alert rule, either a threshold check or a crashloop check, plus its current evaluation state.
type Rule struct {
	ID         string
	Name       string
	Kind       Kind
	ResourceID string
	// OwnerApp is the app that owns a database scoped rule; empty for every other rule.
	OwnerApp string
	// Subject is the app a platform-wide rule is firing for right now; never stored.
	Subject string
	// firing lists the apps a rule that watches every app fires for right now, worst first; never stored.
	firing []firingApp
	// resolvedAfter is how long the alert that just resolved had fired; never stored.
	resolvedAfter time.Duration
	// WorstReplica is the replica slot behind LastValue, set only during evaluation; never stored.
	WorstReplica *int

	// Threshold-kind fields.
	Metric      string
	Comparator  Comparator
	Threshold   float64
	ForDuration time.Duration

	// RestartCountThreshold also means consecutive failed runs for KindScheduledTaskFailure, where RestartWindow is unused.
	RestartCountThreshold int
	RestartWindow         time.Duration

	// ScheduledTaskID is the KindScheduledTaskFailure-only field: which
	// of ResourceID's app's scheduled tasks this rule watches. Empty for
	// every other kind.
	ScheduledTaskID string

	// Backup* fields pick the schedule a KindBackupMissing rule watches. ForDuration is the grace period past the expected interval.
	BackupResourceKind string
	BackupDatabaseName string
	BackupServiceName  string
	BackupVolumeName   string

	// ChannelID attaches an already-connected NotificationChannel; empty
	// for legacy rules, which use NotifyURL/NotifyKind below directly.
	// SLO is the KindSLOBurn-only request-based SLO; nil for every other kind.
	SLO *SLOConfig
	// LogRule is the KindLogPattern/KindLogLevelRate-only match config; nil for every other kind.
	LogRule *LogRuleConfig

	ChannelID  string
	NotifyURL  string
	NotifyKind NotifyKind

	// Enabled reflects both this rule's own flag and, once resolved by a
	// read (GetRule/ListRules*), its attached channel's: a disabled
	// channel silences the rule too.
	Enabled bool
	// OwnEnabled is the rule's stored flag, ignoring the channel. Set by reads only.
	OwnEnabled bool

	// Noise control: Severity and Labels feed silence matchers;
	// ConsecutiveFailures, FlapThreshold and FlapWindow override the
	// control plane defaults when non-zero.
	Severity            string
	Labels              map[string]string
	ConsecutiveFailures int
	FlapThreshold       int
	FlapWindow          time.Duration

	// EscalateChannelID also receives the alert when it stays unread in the Inbox for EscalateAfter; both zero means no escalation.
	EscalateChannelID string
	EscalateAfter     time.Duration

	// Runbook is a URL or short note telling the responder what to do; it rides on the notification and the Inbox item.
	Runbook string

	// Action is one of the Action* kinds run once when the rule starts firing, empty for none.
	Action string

	// Evaluation state, read-only from a caller's perspective: only the
	// evaluator (evaluate.go, crashloop.go) writes these, via
	// UpdateState below.
	PendingSince    *time.Time
	Firing          bool
	FiringSince     *time.Time
	LastEvaluatedAt *time.Time
	LastValue       *float64
}

// ErrRuleNotFound is returned by GetRule when no rule has that ID.
var ErrRuleNotFound = errors.New("alerting: rule not found")

// NewRuleID returns a random URL-safe rule ID, so callers never choose one and cannot collide or predict it.
func NewRuleID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("alerting: generate rule id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// SaveRule creates or replaces a rule's configuration. It never touches evaluation state, which only UpdateState writes.
func (db *DB) SaveRule(ctx context.Context, r Rule) error {
	return saveRule(ctx, db, r)
}

// ReplaceRule saves next only while the stored rule still is prev, evaluation state aside.
// It returns false when the rule changed or is gone.
func (db *DB) ReplaceRule(ctx context.Context, prev, next Rule) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("alerting: replace rule %q: %w", next.ID, err)
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := scanRule(tx.QueryRowContext(ctx, ruleSelectColumns+` WHERE r.id = ?`, prev.ID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("alerting: replace rule %q: %w", next.ID, err)
	}
	if !reflect.DeepEqual(ruleConfig(*cur), ruleConfig(prev)) {
		return false, nil
	}
	if err := saveRule(ctx, tx, next); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("alerting: replace rule %q: %w", next.ID, err)
	}
	return true, nil
}

// ErrRuleChanged is returned when a rule kept changing while a background edit tried to save it.
var ErrRuleChanged = errors.New("alerting: rule changed while saving")

const editRuleAttempts = 3

// editRule applies edit to the stored rule without overwriting a concurrent change or re-creating a
// deleted rule. edit returns false to leave the rule alone, and saved is then false.
func (db *DB) editRule(ctx context.Context, id string, edit func(*Rule) bool) (rule *Rule, saved bool, err error) {
	for range editRuleAttempts {
		cur, err := db.GetRule(ctx, id)
		if err != nil {
			return nil, false, err
		}
		next := *cur
		if !edit(&next) {
			return cur, false, nil
		}
		ok, err := db.ReplaceRule(ctx, *cur, next)
		if err != nil {
			return nil, false, err
		}
		if ok {
			return &next, true, nil
		}
	}
	return nil, false, ErrRuleChanged
}

// ruleConfig drops what evaluation writes, so a pass between load and save is not a change.
func ruleConfig(r Rule) Rule {
	r.PendingSince, r.Firing, r.FiringSince, r.LastEvaluatedAt, r.LastValue = nil, false, nil, nil, nil
	return r
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func saveRule(ctx context.Context, ex execer, r Rule) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := ex.ExecContext(ctx, `
		INSERT INTO alert_rules (
			id, name, kind, resource_id,
			metric, comparator, threshold, for_duration_seconds,
			restart_count_threshold, restart_window_seconds, scheduled_task_id,
			backup_resource_kind, backup_database_name, backup_service_name, backup_volume_name,
			channel_id, notify_url, notify_kind, enabled,
			severity, labels_json, consecutive_failures, flap_threshold, flap_window_seconds,
			slo_json, log_rule_json, escalate_channel_id, escalate_after_seconds, runbook, action, owner_app, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			name = excluded.name,
			kind = excluded.kind,
			resource_id = excluded.resource_id,
			metric = excluded.metric,
			comparator = excluded.comparator,
			threshold = excluded.threshold,
			for_duration_seconds = excluded.for_duration_seconds,
			restart_count_threshold = excluded.restart_count_threshold,
			restart_window_seconds = excluded.restart_window_seconds,
			scheduled_task_id = excluded.scheduled_task_id,
			backup_resource_kind = excluded.backup_resource_kind,
			backup_database_name = excluded.backup_database_name,
			backup_service_name = excluded.backup_service_name,
			backup_volume_name = excluded.backup_volume_name,
			channel_id = excluded.channel_id,
			notify_url = excluded.notify_url,
			notify_kind = excluded.notify_kind,
			enabled = excluded.enabled,
			severity = excluded.severity,
			labels_json = excluded.labels_json,
			consecutive_failures = excluded.consecutive_failures,
			flap_threshold = excluded.flap_threshold,
			flap_window_seconds = excluded.flap_window_seconds,
			slo_json = excluded.slo_json,
			log_rule_json = excluded.log_rule_json,
			escalate_channel_id = excluded.escalate_channel_id,
			escalate_after_seconds = excluded.escalate_after_seconds,
			runbook = excluded.runbook,
			action = excluded.action,
			owner_app = excluded.owner_app,
			updated_at = excluded.updated_at
	`,
		r.ID, r.Name, string(r.Kind), r.ResourceID,
		r.Metric, string(r.Comparator), r.Threshold, int64(r.ForDuration.Seconds()),
		r.RestartCountThreshold, int64(r.RestartWindow.Seconds()), r.ScheduledTaskID,
		r.BackupResourceKind, r.BackupDatabaseName, r.BackupServiceName, r.BackupVolumeName,
		nullIfEmpty(r.ChannelID), r.NotifyURL, string(r.NotifyKind), boolToInt(r.Enabled),
		severityOrDefault(r.Severity), encodeLabels(r.Labels), r.ConsecutiveFailures, r.FlapThreshold, int64(r.FlapWindow.Seconds()),
		encodeConfig(r.SLO), encodeConfig(r.LogRule), r.EscalateChannelID, int64(r.EscalateAfter.Seconds()), r.Runbook, nullIfEmpty(r.Action), r.OwnerApp, now, now,
	)
	if err != nil {
		return fmt.Errorf("alerting: save rule %q: %w", r.ID, err)
	}
	return nil
}

// GetRule returns the rule with this ID, or ErrRuleNotFound.
func (db *DB) GetRule(ctx context.Context, id string) (*Rule, error) {
	row := db.QueryRowContext(ctx, ruleSelectColumns+` WHERE r.id = ?`, id)
	r, err := scanRule(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRuleNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("alerting: get rule %q: %w", id, err)
	}
	return r, nil
}

// ListRules returns every rule, ordered by name.
func (db *DB) ListRules(ctx context.Context) ([]Rule, error) {
	rows, err := db.QueryContext(ctx, ruleSelectColumns+` ORDER BY r.name`)
	if err != nil {
		return nil, fmt.Errorf("alerting: list rules: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("alerting: scan rule row: %w", err)
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate rule rows: %w", err)
	}
	return out, nil
}

// ListEnabledRules returns only enabled rules; disabled ones are skipped before any metrics query.
func (db *DB) ListEnabledRules(ctx context.Context) ([]Rule, error) {
	rows, err := db.QueryContext(ctx, ruleSelectColumns+` WHERE r.enabled = 1 ORDER BY r.name`)
	if err != nil {
		return nil, fmt.Errorf("alerting: list enabled rules: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("alerting: scan rule row: %w", err)
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate rule rows: %w", err)
	}
	return out, nil
}

// ListRulesForResource returns every rule scoped to resourceID, enabled or not, ordered by name.
func (db *DB) ListRulesForResource(ctx context.Context, resourceID string) ([]Rule, error) {
	rows, err := db.QueryContext(ctx, ruleSelectColumns+` WHERE r.resource_id = ? ORDER BY r.name`, resourceID)
	if err != nil {
		return nil, fmt.Errorf("alerting: list rules for resource %q: %w", resourceID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("alerting: scan rule row: %w", err)
		}
		out = append(out, *r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate rule rows: %w", err)
	}
	return out, nil
}

// ListRulesByOwnerApp returns the rules app owns, including ones on a resource it no longer links.
func (db *DB) ListRulesByOwnerApp(ctx context.Context, app string) ([]Rule, error) {
	if app == "" {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, ruleSelectColumns+` WHERE r.owner_app = ? ORDER BY r.name`, app)
	if err != nil {
		return nil, fmt.Errorf("alerting: list rules of app %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Rule
	for rows.Next() {
		r, err := scanRule(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("alerting: scan rule of app %q: %w", app, err)
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// DeleteRule removes a rule by ID. Deleting a rule that doesn't exist is
// not an error, matching internal/store.DeleteDesiredService's own
// idempotent-delete convention.
func (db *DB) DeleteRule(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM alert_rules WHERE id = ?`, id); err != nil {
		return fmt.Errorf("alerting: delete rule %q: %w", id, err)
	}
	return nil
}

// UpdateState persists a rule's new evaluation state after one
// evaluator pass. The only method that writes Pending/Firing/
// LastEvaluated/LastValue; SaveRule above never touches them.
func (db *DB) UpdateState(ctx context.Context, id string, pendingSince, firingSince *time.Time, firing bool, evaluatedAt time.Time, value *float64) error {
	_, err := db.ExecContext(ctx, `
		UPDATE alert_rules SET
			pending_since = ?,
			firing = ?,
			firing_since = ?,
			last_evaluated_at = ?,
			last_value = ?,
			updated_at = ?
		WHERE id = ?
	`,
		formatNullableTime(pendingSince), boolToInt(firing), formatNullableTime(firingSince),
		evaluatedAt.UTC().Format(time.RFC3339Nano), value, time.Now().UTC().Format(time.RFC3339Nano),
		id,
	)
	if err != nil {
		return fmt.Errorf("alerting: update state for rule %q: %w", id, err)
	}
	return nil
}

// Effective notify_url and notify_kind come from the attached channel when set, else from the row's own columns (legacy rows or a deleted channel).
const ruleSelectColumns = `
	SELECT r.id, r.name, r.kind, r.resource_id,
		r.metric, r.comparator, r.threshold, r.for_duration_seconds,
		r.restart_count_threshold, r.restart_window_seconds, r.scheduled_task_id,
		r.backup_resource_kind, r.backup_database_name, r.backup_service_name, r.backup_volume_name,
		r.channel_id, COALESCE(c.notify_url, r.notify_url), COALESCE(c.kind, r.notify_kind),
		r.enabled, c.enabled,
		r.severity, r.labels_json, r.consecutive_failures, r.flap_threshold, r.flap_window_seconds,
		r.slo_json, r.log_rule_json, r.escalate_channel_id, r.escalate_after_seconds, r.runbook, r.action, r.owner_app,
		r.pending_since, r.firing, r.firing_since, r.last_evaluated_at, r.last_value
	FROM alert_rules r
	LEFT JOIN notification_channels c ON c.id = r.channel_id`

func scanRule(scan func(dest ...any) error) (*Rule, error) {
	var (
		r                            Rule
		kind, comparator, notifyKind string
		forDurationSeconds           int64
		restartWindowSeconds         int64
		channelID                    sql.NullString
		enabledInt, firingInt        int
		channelEnabled               sql.NullInt64
		pendingSince, firingSince    sql.NullString
		lastEvaluatedAt              sql.NullString
		lastValue                    sql.NullFloat64
		labelsJSON                   string
		flapWindowSeconds            int64
		sloJSON, logRuleJSON         string
		escalateAfterSeconds         int64
		action                       sql.NullString
	)
	err := scan(
		&r.ID, &r.Name, &kind, &r.ResourceID,
		&r.Metric, &comparator, &r.Threshold, &forDurationSeconds,
		&r.RestartCountThreshold, &restartWindowSeconds, &r.ScheduledTaskID,
		&r.BackupResourceKind, &r.BackupDatabaseName, &r.BackupServiceName, &r.BackupVolumeName,
		&channelID, &r.NotifyURL, &notifyKind,
		&enabledInt, &channelEnabled,
		&r.Severity, &labelsJSON, &r.ConsecutiveFailures, &r.FlapThreshold, &flapWindowSeconds,
		&sloJSON, &logRuleJSON, &r.EscalateChannelID, &escalateAfterSeconds, &r.Runbook, &action, &r.OwnerApp,
		&pendingSince, &firingInt, &firingSince, &lastEvaluatedAt, &lastValue,
	)
	if err != nil {
		return nil, err
	}

	r.Kind = Kind(kind)
	r.Comparator = Comparator(comparator)
	r.NotifyKind = NotifyKind(notifyKind)
	r.ChannelID = channelID.String
	r.ForDuration = time.Duration(forDurationSeconds) * time.Second
	r.RestartWindow = time.Duration(restartWindowSeconds) * time.Second
	// A disabled channel silences every rule attached to it too, not
	// just ones explicitly disabled themselves.
	r.OwnEnabled = enabledInt != 0
	r.Enabled = r.OwnEnabled && (!channelEnabled.Valid || channelEnabled.Int64 != 0)
	r.Firing = firingInt != 0
	r.Labels = decodeLabels(labelsJSON)
	r.FlapWindow = time.Duration(flapWindowSeconds) * time.Second
	r.SLO = decodeSLO(sloJSON)
	r.LogRule = decodeLogRule(logRuleJSON)
	r.EscalateAfter = time.Duration(escalateAfterSeconds) * time.Second
	r.Action = action.String

	pendingT, err := parseNullableTime(pendingSince)
	if err != nil {
		return nil, fmt.Errorf("parse pending_since: %w", err)
	}
	r.PendingSince = pendingT

	firingT, err := parseNullableTime(firingSince)
	if err != nil {
		return nil, fmt.Errorf("parse firing_since: %w", err)
	}
	r.FiringSince = firingT

	lastEvalT, err := parseNullableTime(lastEvaluatedAt)
	if err != nil {
		return nil, fmt.Errorf("parse last_evaluated_at: %w", err)
	}
	r.LastEvaluatedAt = lastEvalT
	if lastValue.Valid {
		v := lastValue.Float64
		r.LastValue = &v
	}

	return &r, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func formatNullableTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseNullableTime(s sql.NullString) (*time.Time, error) {
	if !s.Valid || s.String == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339Nano, s.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}
