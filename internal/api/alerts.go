package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbstats"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// AlertRules is the narrow surface the alert-rule handlers need from alerting.DB.
type AlertRules interface {
	SaveRule(ctx context.Context, r alerting.Rule) error
	ReplaceRule(ctx context.Context, prev, next alerting.Rule) (bool, error)
	GetRule(ctx context.Context, id string) (*alerting.Rule, error)
	ListRulesForResource(ctx context.Context, resourceID string) ([]alerting.Rule, error)
	DeleteRule(ctx context.Context, id string) error
	ListRulesByOwnerApp(ctx context.Context, app string) ([]alerting.Rule, error)
}

// ruleResource is the wire shape for an alert rule, with durations as strings such as 2m.
// ID and ResourceID are server-assigned; ResourceID is server-checked against the app in the URL.
type ruleResource struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	ResourceID string `json:"resource_id,omitempty"`
	ChannelID  string `json:"channel_id,omitempty"`

	// Threshold-kind fields, ignored (left at zero value) for a
	// crashloop-kind rule, mirroring alerting.Rule's own shape.
	Metric      string  `json:"metric,omitempty"`
	Comparator  string  `json:"comparator,omitempty"`
	Threshold   float64 `json:"threshold"`
	ForDuration string  `json:"for_duration,omitempty"`

	// Crashloop-kind fields, ignored for a threshold-kind rule.
	RestartCountThreshold int    `json:"restart_count_threshold"`
	RestartWindow         string `json:"restart_window,omitempty"`

	// KindScheduledTaskFailure-only field: which of this app's scheduled
	// tasks the rule watches. RestartCountThreshold above doubles as its
	// consecutive-failure threshold; see alerting.Rule's own doc comment.
	ScheduledTaskID string `json:"scheduled_task_id,omitempty"`

	// KindBackupMissing-only fields: which database or service volume the
	// rule watches. ForDuration above doubles as its overdue grace period;
	// see alerting.Rule's own doc comment.
	BackupResourceKind string `json:"backup_resource_kind,omitempty"`
	BackupDatabaseName string `json:"backup_database_name,omitempty"`
	BackupServiceName  string `json:"backup_service_name,omitempty"`
	BackupVolumeName   string `json:"backup_volume_name,omitempty"`

	// KindSLOBurn-only field: the request-based SLO the rule watches.
	SLO *alerting.SLOConfig `json:"slo,omitempty"`

	// KindLogPattern and KindLogLevelRate only: what the rule matches and how much.
	LogRule *alerting.LogRuleConfig `json:"log_rule,omitempty"`

	NotifyURL  string `json:"notify_url,omitempty"`
	NotifyKind string `json:"notify_kind,omitempty"`
	Enabled    bool   `json:"enabled"`
	// Response-only: the stored flag, while Enabled is also false when the channel is paused.
	OwnEnabled bool `json:"own_enabled"`

	// Response-only on create and update: problems that do not block the
	// save but mean the rule will not behave as the caller probably expects.
	Warnings []string `json:"warnings,omitempty"`

	// Noise control. Severity and Labels feed silence matchers;
	// ConsecutiveFailures, FlapThreshold and FlapWindow override the
	// control plane defaults (zero keeps the default).
	Severity            string            `json:"severity,omitempty"`
	Labels              map[string]string `json:"labels,omitempty"`
	ConsecutiveFailures int               `json:"consecutive_failures,omitempty"`
	FlapThreshold       int               `json:"flap_threshold,omitempty"`
	FlapWindow          string            `json:"flap_window,omitempty"`

	// Escalation: a second channel that also receives the alert once it has fired for escalate_after without an Inbox read.
	EscalateChannelID string `json:"escalate_channel_id,omitempty"`
	EscalateAfter     string `json:"escalate_after,omitempty"`

	// Runbook is a URL or short note shown in the notification and the Inbox item.
	Runbook string `json:"runbook,omitempty"`
	// Action runs once when the rule starts firing: restart_app, redeploy_app or run_cleanup.
	Action string `json:"action,omitempty"`

	// Response-only: set when an active silence or maintenance window
	// currently mutes this rule.
	Silenced   bool   `json:"silenced,omitempty"`
	SilencedBy string `json:"silenced_by,omitempty"`

	// Evaluation state is response-only: toRule ignores it, and only the evaluator writes it.
	Firing          bool       `json:"firing,omitempty"`
	PendingSince    *time.Time `json:"pending_since,omitempty"`
	FiringSince     *time.Time `json:"firing_since,omitempty"`
	LastEvaluatedAt *time.Time `json:"last_evaluated_at,omitempty"`
	LastValue       *float64   `json:"last_value,omitempty"`
}

func toRuleResource(r alerting.Rule) ruleResource {
	out := ruleResource{
		ID:                    r.ID,
		Name:                  r.Name,
		Kind:                  string(r.Kind),
		ResourceID:            r.ResourceID,
		ChannelID:             r.ChannelID,
		Metric:                r.Metric,
		Comparator:            string(r.Comparator),
		Threshold:             r.Threshold,
		RestartCountThreshold: r.RestartCountThreshold,
		ScheduledTaskID:       r.ScheduledTaskID,
		BackupResourceKind:    r.BackupResourceKind,
		BackupDatabaseName:    r.BackupDatabaseName,
		BackupServiceName:     r.BackupServiceName,
		BackupVolumeName:      r.BackupVolumeName,
		SLO:                   r.SLO,
		LogRule:               r.LogRule,
		NotifyURL:             r.NotifyURL,
		NotifyKind:            string(r.NotifyKind),
		Enabled:               r.Enabled,
		OwnEnabled:            r.OwnEnabled,
		Severity:              r.Severity,
		Labels:                r.Labels,
		ConsecutiveFailures:   r.ConsecutiveFailures,
		FlapThreshold:         r.FlapThreshold,
		EscalateChannelID:     r.EscalateChannelID,
		Runbook:               r.Runbook,
		Action:                r.Action,
		Firing:                r.Firing,
		PendingSince:          r.PendingSince,
		FiringSince:           r.FiringSince,
		LastEvaluatedAt:       r.LastEvaluatedAt,
		LastValue:             r.LastValue,
	}
	if r.ForDuration > 0 {
		out.ForDuration = r.ForDuration.String()
	}
	if r.RestartWindow > 0 {
		out.RestartWindow = r.RestartWindow.String()
	}
	if r.EscalateAfter > 0 {
		out.EscalateAfter = r.EscalateAfter.String()
	}
	if r.FlapWindow > 0 {
		out.FlapWindow = r.FlapWindow.String()
	}
	return out
}

// toRule converts a request body into an alerting.Rule, validating it
// along the way. id is assigned by the caller (handleCreateAlertRule),
// never taken from the resource itself.
func (a ruleResource) toRule(id string) (alerting.Rule, error) {
	if a.Name == "" {
		return alerting.Rule{}, errors.New("name is required")
	}
	if strings.ContainsFunc(a.Name, unicode.IsControl) {
		return alerting.Rule{}, errors.New(msgRuleNameControlChars)
	}

	kind := alerting.Kind(a.Kind)
	switch kind {
	case alerting.KindThreshold, alerting.KindBudgetThreshold, alerting.KindCrashloop, alerting.KindOOMKilled, alerting.KindCertExpiry, alerting.KindPatchStatus, alerting.KindScheduledTaskFailure, alerting.KindJobFailing, alerting.KindScheduledTaskMissed, alerting.KindScheduledTaskRunningLong, alerting.KindNodeDiskSpace, alerting.KindNodeHostGuardrail, alerting.KindNodeResourceUsage, alerting.KindNodeCPU, alerting.KindNodeMemory, alerting.KindCPUPressure, alerting.KindDockerLogHazard, alerting.KindDomainHealth, alerting.KindBackupMissing, alerting.KindDatabaseConnections, alerting.KindDatabaseDisk, alerting.KindDatabaseBackupFailing, alerting.KindDatabaseDown, alerting.KindDatabaseBackupStale, alerting.KindPoolerSaturated, alerting.KindNodeOffline, alerting.KindMeshLinkDown, alerting.KindNodeCertExpiring, alerting.KindControlPlaneBackupStale, alerting.KindLogArchiveStale, alerting.KindExportBehind, alerting.KindBackupCopyBehind, alerting.KindBackupSizeAnomaly, alerting.KindReplicaLag, alerting.KindBackupDuration, alerting.KindCostAnomaly, alerting.KindBackupUnprotected, alerting.KindDeployDurationRegression, alerting.KindRegistryRefreshFailing, alerting.KindDNSCredentialFailing, alerting.KindRestoreDrillFailed, alerting.KindReconcilerLagging, alerting.KindAuditChainBroken, alerting.KindSecretRefFailing, alerting.KindSecretExpiring, alerting.KindCertWriteFailing, alerting.KindCertServedMismatch, alerting.KindDatabaseCrashLoop, alerting.KindDatabaseDiskGrowth, alerting.KindDatabaseConnectionsSaturated, alerting.KindDatabaseBackupMissing, alerting.KindDatabaseCacheHitLow, alerting.KindDatabaseLongQueries, alerting.KindSLOBurn, alerting.KindVersionSkew, alerting.KindEmailDeliveryFailing, alerting.KindCleanupFailing, alerting.KindUPSOnBattery, alerting.KindQueryWatch, alerting.KindBackupFailed, alerting.KindDeployFailed, alerting.KindMonitorDown, alerting.KindMonitorUnknown, alerting.KindAppUnhealthy, alerting.KindAdvisoryMatch, alerting.KindVulnNewCritical, alerting.KindVolumeUsage,
		alerting.KindQueueBacklog, alerting.KindQueueFailures,
		alerting.KindLogPattern, alerting.KindLogLevelRate,
		alerting.KindCertExpiring, alerting.KindCertRenewalStalled, alerting.KindDomainNotResolving,
		alerting.KindDomainTrafficDrop, alerting.KindParkedDomainCertExpiry, alerting.KindDomainRegistrationExpiry:
	default:
		return alerting.Rule{}, fmt.Errorf("kind %q is not a supported rule kind", a.Kind)
	}

	forDuration, err := parseOptionalDuration(a.ForDuration)
	if err != nil {
		return alerting.Rule{}, fmt.Errorf("for_duration: %w", err)
	}
	restartWindow, err := parseOptionalDuration(a.RestartWindow)
	if err != nil {
		return alerting.Rule{}, fmt.Errorf("restart_window: %w", err)
	}

	flapWindow, err := parseOptionalDuration(a.FlapWindow)
	if err != nil {
		return alerting.Rule{}, fmt.Errorf("flap_window: %w", err)
	}
	if a.Severity != "" && a.Severity != alerting.SeverityInfo && a.Severity != alerting.SeverityWarning && a.Severity != alerting.SeverityCritical {
		return alerting.Rule{}, fmt.Errorf("severity must be %q, %q or %q", alerting.SeverityInfo, alerting.SeverityWarning, alerting.SeverityCritical)
	}
	if a.ConsecutiveFailures < 0 || a.FlapThreshold < 0 {
		return alerting.Rule{}, errors.New("consecutive_failures and flap_threshold must not be negative")
	}
	escalateAfter, err := parseOptionalDuration(a.EscalateAfter)
	if err != nil {
		return alerting.Rule{}, fmt.Errorf("escalate_after: %w", err)
	}
	if escalateAfter < 0 || (a.EscalateChannelID == "") != (escalateAfter == 0) {
		return alerting.Rule{}, errors.New("escalate_channel_id and a positive escalate_after must be set together")
	}

	runbook := strings.TrimSpace(a.Runbook)

	action := strings.TrimSpace(a.Action)
	if !alerting.ValidAction(action) {
		return alerting.Rule{}, errors.New("action must be restart_app, redeploy_app or run_cleanup")
	}

	r := alerting.Rule{
		Runbook:               runbook,
		Action:                action,
		Severity:              a.Severity,
		Labels:                a.Labels,
		ConsecutiveFailures:   a.ConsecutiveFailures,
		FlapThreshold:         a.FlapThreshold,
		FlapWindow:            flapWindow,
		EscalateChannelID:     a.EscalateChannelID,
		EscalateAfter:         escalateAfter,
		ID:                    id,
		Name:                  a.Name,
		Kind:                  kind,
		ResourceID:            a.ResourceID,
		Metric:                a.Metric,
		Comparator:            alerting.Comparator(a.Comparator),
		Threshold:             a.Threshold,
		ForDuration:           forDuration,
		RestartCountThreshold: a.RestartCountThreshold,
		RestartWindow:         restartWindow,
		ScheduledTaskID:       a.ScheduledTaskID,
		BackupResourceKind:    a.BackupResourceKind,
		BackupDatabaseName:    a.BackupDatabaseName,
		BackupServiceName:     a.BackupServiceName,
		BackupVolumeName:      a.BackupVolumeName,
		ChannelID:             a.ChannelID,
		SLO:                   a.SLO,
		LogRule:               a.LogRule,
		NotifyURL:             a.NotifyURL,
		NotifyKind:            alerting.NotifyKind(a.NotifyKind),
		Enabled:               a.Enabled,
	}

	switch kind {
	case alerting.KindQueueBacklog, alerting.KindQueueFailures:
		if err := alerting.ValidateQueueRule(r); err != nil {
			return alerting.Rule{}, err
		}
	case alerting.KindThreshold:
		if r.Metric == "" {
			return alerting.Rule{}, errors.New("metric is required for a threshold rule")
		}
		// Database size series exist only on the database's resource, so any other scope reads nothing.
		if db, ok := strings.CutPrefix(r.Metric, telemetry.MetricDBSizePrefix); ok && r.ResourceID != dbstats.ResourceID(db) {
			return alerting.Rule{}, fmt.Errorf("metric %s%s needs resource_id %q, a database this app links", telemetry.MetricDBSizePrefix, db, dbstats.ResourceID(db))
		}
		switch r.Comparator {
		case alerting.GreaterThan, alerting.LessThan, alerting.GreaterOrEqual, alerting.LessOrEqual:
		default:
			return alerting.Rule{}, fmt.Errorf("comparator must be one of %q, %q, %q, %q",
				alerting.GreaterThan, alerting.LessThan, alerting.GreaterOrEqual, alerting.LessOrEqual)
		}
	case alerting.KindCrashloop, alerting.KindOOMKilled:
		if r.RestartCountThreshold <= 0 {
			return alerting.Rule{}, fmt.Errorf("restart_count_threshold must be a positive integer for a %s rule", kind)
		}
		if r.RestartWindow <= 0 {
			return alerting.Rule{}, fmt.Errorf("restart_window must be a positive duration for a %s rule", kind)
		}
	case alerting.KindCPUPressure:
		if !alerting.ValidCPUSignal(r.Metric) {
			return alerting.Rule{}, fmt.Errorf("metric must be one of %q, %q, %q, %q for a cpu_pressure rule",
				alerting.CPUSignalHostBusy, alerting.CPUSignalHostSteal, alerting.CPUSignalContainer, alerting.CPUSignalPlatform)
		}
		if r.Threshold < 0 || r.ForDuration < 0 {
			return alerting.Rule{}, errors.New("threshold and for_duration must not be negative")
		}
	case alerting.KindScheduledTaskFailure:
		if r.ScheduledTaskID == "" {
			return alerting.Rule{}, errors.New("scheduled_task_id is required for a scheduled_task_failure rule")
		}
		if r.RestartCountThreshold <= 0 {
			return alerting.Rule{}, errors.New("restart_count_threshold must be a positive integer for a scheduled_task_failure rule")
		}
	case alerting.KindScheduledTaskMissed, alerting.KindScheduledTaskRunningLong:
		if r.ScheduledTaskID == "" {
			return alerting.Rule{}, fmt.Errorf("scheduled_task_id is required for a %s rule", r.Kind)
		}
	case alerting.KindCertExpiring:
		if r.Threshold < 0 {
			return alerting.Rule{}, errors.New("threshold (days) must not be negative for a cert_expiring rule")
		}
	case alerting.KindDomainTrafficDrop:
		if r.Threshold < 0 || r.Threshold > 100 {
			return alerting.Rule{}, errors.New("threshold is a percentage between 0 and 100 for a domain_traffic_drop rule")
		}
		if r.ForDuration < 0 || r.ForDuration > 24*time.Hour {
			return alerting.Rule{}, errors.New("for_duration is the comparison window, up to 24h, for a domain_traffic_drop rule")
		}
		if r.RestartCountThreshold < 0 {
			return alerting.Rule{}, errors.New("restart_count_threshold is the minimum baseline request count and must not be negative")
		}
	case alerting.KindParkedDomainCertExpiry:
		if r.Threshold < 0 {
			return alerting.Rule{}, errors.New("threshold (days) must not be negative for a parked_domain_cert_expiry rule")
		}
	case alerting.KindDomainRegistrationExpiry:
		if r.Threshold < 0 {
			return alerting.Rule{}, errors.New("threshold (days) must not be negative for a domain_registration_expiry rule")
		}
	case alerting.KindSLOBurn:
		if r.SLO == nil {
			return alerting.Rule{}, errors.New("slo is required for an slo_burn rule")
		}
		if err := r.SLO.Validate(); err != nil {
			return alerting.Rule{}, fmt.Errorf("slo: %w", err)
		}
	case alerting.KindLogPattern, alerting.KindLogLevelRate:
		if r.LogRule == nil {
			return alerting.Rule{}, fmt.Errorf("log_rule is required for a %s rule", r.Kind)
		}
		if r.LogRule.Scoped() && r.ResourceID != alerting.LogScopeResource {
			return alerting.Rule{}, errors.New("log_rule sources and selector need POST /api/v1/log-alerts")
		}
		if err := r.LogRule.Validate(r.Kind, alerting.LogRulePolicyFromEnv()); err != nil {
			return alerting.Rule{}, fmt.Errorf("log_rule: %w", err)
		}
	case alerting.KindDatabaseConnections, alerting.KindDatabaseDisk, alerting.KindDatabaseBackupFailing, alerting.KindDatabaseDown, alerting.KindDatabaseBackupStale, alerting.KindPoolerSaturated:
		if r.BackupDatabaseName == "" {
			return alerting.Rule{}, fmt.Errorf("backup_database_name is required for a %s rule", r.Kind)
		}
		if r.Kind == alerting.KindDatabaseBackupStale {
			if r.Threshold < 0 || r.Threshold > 8760 {
				return alerting.Rule{}, errors.New("threshold is an age in hours between 0 and 8760")
			}
		} else if r.Kind == alerting.KindPoolerSaturated {
			if r.Threshold < 0 || r.Threshold > 3600 {
				return alerting.Rule{}, errors.New("threshold is a queue wait in seconds between 0 and 3600")
			}
		} else if r.Threshold < 0 || r.Threshold > 100 {
			return alerting.Rule{}, errors.New("threshold is a percentage between 0 and 100")
		}
		r.BackupResourceKind = store.BackupResourceKindDatabase
	case alerting.KindBackupMissing:
		switch r.BackupResourceKind {
		case store.BackupResourceKindDatabase:
			if r.BackupDatabaseName == "" {
				return alerting.Rule{}, errors.New("backup_database_name is required for a backup_missing rule watching a database")
			}
		case store.BackupResourceKindVolume:
			if r.BackupServiceName == "" || r.BackupVolumeName == "" {
				return alerting.Rule{}, errors.New("backup_service_name and backup_volume_name are required for a backup_missing rule watching a service volume")
			}
		default:
			return alerting.Rule{}, fmt.Errorf("backup_resource_kind must be %q or %q", store.BackupResourceKindDatabase, store.BackupResourceKindVolume)
		}
	}

	return r, nil
}

const msgRuleNameControlChars = "name must not contain control characters"

// parseOptionalDuration parses a Go duration string, treating an empty string as zero.
func parseOptionalDuration(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("must be a valid duration (e.g. \"60s\"): %w", err)
	}
	if d < 0 {
		return 0, fmt.Errorf("must not be negative, got %q: use a value such as \"60s\"", raw)
	}
	return d, nil
}

// validateAlertRuleReferences checks that scheduled_task_id belongs to appName and channel_id names a saved channel.
// It writes the error response and returns false on failure.
func (rt *Router) validateAlertRuleReferences(w http.ResponseWriter, r *http.Request, appName, op string, rule alerting.Rule) bool {
	if limit := rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyAlertRunbookMaxChars); utf8.RuneCountInString(rule.Runbook) > limit {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("runbook must be at most %d characters", limit))
		return false
	}
	if rule.ScheduledTaskID != "" {
		task, err := rt.scheduledTasks.GetScheduledTask(r.Context(), rule.ScheduledTaskID)
		if errors.Is(err, store.ErrScheduledTaskNotFound) || (err == nil && task.ServiceName != appName) {
			writeError(w, http.StatusBadRequest, "unknown scheduled_task_id")
			return false
		} else if err != nil {
			rt.internalError(w, "api: "+op+": look up scheduled task failed", err, slog.String("scheduled_task_id", rule.ScheduledTaskID))
			return false
		}
	}

	if alerting.IsQueueKind(rule.Kind) {
		svc, err := rt.apps.GetDesiredService(r.Context(), appName)
		if err != nil {
			rt.internalError(w, "api: "+op+": load app failed", err, slog.String("name", appName))
			return false
		}
		if !rt.checkQueueRef(w, r, svc, rule.Metric) {
			return false
		}
	}

	if alerting.IsDatabaseKind(rule.Kind) {
		if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, "unknown backup_database_name"), databaseRef(rule.BackupDatabaseName)) {
			return false
		}
		if _, err := rt.databases.GetDesiredDatabase(r.Context(), rule.BackupDatabaseName); errors.Is(err, store.ErrDatabaseNotFound) {
			writeError(w, http.StatusBadRequest, "unknown backup_database_name")
			return false
		} else if err != nil {
			rt.internalError(w, "api: "+op+": look up database failed", err)
			return false
		}
	}

	if rule.Kind == alerting.KindBackupMissing {
		switch rule.BackupResourceKind {
		case store.BackupResourceKindDatabase:
			if !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusBadRequest, "unknown backup_database_name"), databaseRef(rule.BackupDatabaseName)) {
				return false
			}
			if _, err := rt.databases.GetDesiredDatabase(r.Context(), rule.BackupDatabaseName); errors.Is(err, store.ErrDatabaseNotFound) {
				writeError(w, http.StatusBadRequest, "unknown backup_database_name")
				return false
			} else if err != nil {
				rt.internalError(w, "api: "+op+": look up database failed", err, slog.String("backup_database_name", rule.BackupDatabaseName))
				return false
			}
		case store.BackupResourceKindVolume:
			// A volume's owning service is always this app, since backup endpoints derive it from the URL.
			if rule.BackupServiceName != appName {
				writeError(w, http.StatusBadRequest, "unknown backup_service_name/backup_volume_name")
				return false
			}
			if _, err := rt.serviceVolumeBackupSchedule.GetServiceVolumeBackupSchedule(r.Context(), rule.BackupServiceName, rule.BackupVolumeName); errors.Is(err, store.ErrServiceVolumeBackupNotFound) {
				writeError(w, http.StatusBadRequest, "unknown backup_service_name/backup_volume_name: no backup schedule has ever been configured for that volume")
				return false
			} else if err != nil {
				rt.logger.Error("api: "+op+": look up service volume backup schedule failed", slog.String("error", err.Error()),
					slog.String("backup_service_name", rule.BackupServiceName), slog.String("backup_volume_name", rule.BackupVolumeName))
				writeError(w, http.StatusInternalServerError, "internal error")
				return false
			}
		}
	}

	if rule.ChannelID != "" {
		if rt.notificationChannels == nil {
			writeError(w, http.StatusNotImplemented, "notification channels are not configured on this control plane")
			return false
		}
		if !rt.requireChannelForApp(w, r, rule.ChannelID, appName, op) {
			return false
		}
	}

	if rule.EscalateChannelID != "" {
		if rt.notificationChannels == nil {
			writeError(w, http.StatusNotImplemented, "notification channels are not configured on this control plane")
			return false
		}
		if !rt.requireChannelForApp(w, r, rule.EscalateChannelID, appName, op) {
			return false
		}
	}

	return true
}

// handleCreateAlertRule handles POST /api/v1/apps/{name}/alerts. resource_id is the app resource unless a domain_traffic_drop body names a domain:<host> the app owns.
func (rt *Router) handleCreateAlertRule(w http.ResponseWriter, r *http.Request) {
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}

	name := r.PathValue("name")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: create alert rule: load app failed", err, slog.String("name", name))
		return
	}

	var req ruleResource
	if !decodeReq(w, r, &req) {
		return
	}
	scope, ok := rt.alertScopeFor(w, r, name, svc, req)
	if !ok {
		return
	}
	req.ResourceID = scope

	id, err := alerting.NewRuleID()
	if err != nil {
		rt.internalError(w, "api: create alert rule: generate id failed", err, slog.String("name", name))
		return
	}

	rule, err := req.toRule(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ownDatabaseRule(&rule, name)

	if !rt.validateAlertRuleReferences(w, r, name, "create alert rule", rule) {
		return
	}
	if !rt.authorizeRuleAction(w, r, name, rule, nil) {
		return
	}

	if err := rt.alertRules.SaveRule(r.Context(), rule); err != nil {
		rt.internalError(w, "api: create alert rule failed", err, slog.String("name", name), slog.String("rule_id", id))
		return
	}

	// Re-fetched so the response carries resolved notify_url/notify_kind,
	// which rule itself doesn't have until read back through the join.
	saved, err := rt.alertRules.GetRule(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: create alert rule: reload after save failed", err, slog.String("rule_id", id))
		return
	}

	rt.changes.Publish(changeAlerts, r.PathValue("name"))
	res := toRuleResource(*saved)
	res.NotifyURL = rt.notifyTargetFor(r, saved.NotifyKind, saved.NotifyURL)
	res.Warnings = ruleWarnings(*saved)
	writeJSON(w, http.StatusCreated, res)
}

// alertRuleNoDestinationWarning is returned when a rule has nowhere to notify.
const alertRuleNoDestinationWarning = "no notification channel is set (channel_id or notify_url), so this rule will fire without notifying anyone"

// ruleWarnings lists non-blocking problems with a saved rule. There is no
// default channel to fall back to, so an unset destination is always silent.
func ruleWarnings(r alerting.Rule) []string {
	if r.ChannelID == "" && r.NotifyURL == "" {
		return []string{alertRuleNoDestinationWarning}
	}
	return nil
}

// handleUpdateAlertRule handles PUT /api/v1/apps/{name}/alerts/{id}: a full replace, or with ?keep_unset=true only the sent fields.
func (rt *Router) handleUpdateAlertRule(w http.ResponseWriter, r *http.Request) {
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}

	name := r.PathValue("name")
	id := r.PathValue("id")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: update alert rule: load app failed", err, slog.String("name", name))
		return
	}

	existing, err := rt.alertRules.GetRule(r.Context(), id)
	if errors.Is(err, alerting.ErrRuleNotFound) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: update alert rule: load rule failed", err, slog.String("rule_id", id))
		return
	}
	if !rt.alertRuleOwnedByApp(r.Context(), name, svc, existing) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	}

	if !rt.authorizeStoredDatabaseRule(w, r, *existing) {
		return
	}

	req, ok := decodeAlertRuleUpdate(w, r, *existing)
	if !ok {
		return
	}
	scope, ok := rt.alertScopeFor(w, r, name, svc, req)
	if !ok {
		return
	}
	req.ResourceID = scope

	rule, err := req.toRule(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ownDatabaseRule(&rule, name)

	if !rt.validateAlertRuleReferences(w, r, name, "update alert rule", rule) {
		return
	}
	if !rt.authorizeRuleAction(w, r, name, rule, existing) {
		return
	}

	replaced, err := rt.alertRules.ReplaceRule(r.Context(), *existing, rule)
	if err != nil {
		rt.internalError(w, "api: update alert rule failed", err, slog.String("name", name), slog.String("rule_id", id))
		return
	}
	if !replaced {
		writeError(w, http.StatusConflict, "This rule was changed since it was loaded. Load it again and retry.")
		return
	}

	saved, err := rt.alertRules.GetRule(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: update alert rule: reload after save failed", err, slog.String("rule_id", id))
		return
	}

	res := toRuleResource(*saved)
	// A partial update can leave a stored destination the caller never sent, so it is masked like a list.
	res.NotifyURL = rt.notifyTargetFor(r, saved.NotifyKind, saved.NotifyURL)
	writeJSON(w, http.StatusOK, res)
}

// handleListAlertRules lists every rule for this app, including disabled ones, so a paused rule can be re-enabled.
func (rt *Router) handleListAlertRules(w http.ResponseWriter, r *http.Request) {
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}

	name := r.PathValue("name")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: list alert rules: load app failed", err, slog.String("name", name))
		return
	}

	rules, err := rt.alertRules.ListRulesForResource(r.Context(), resourceIDForApp(name))
	if err != nil {
		rt.internalError(w, "api: list alert rules failed", err, slog.String("name", name))
		return
	}
	rules = append(rules, rt.domainScopedAlertRules(r.Context(), svc)...)
	dbRules, err := rt.databaseScopedAlertRules(r, name)
	if err != nil {
		rt.internalError(w, "api: list alert rules: database rules", err, slog.String("name", name))
		return
	}
	rules = append(rules, dbRules...)

	out := make([]ruleResource, 0, len(rules))
	for _, rl := range rules {
		res := toRuleResource(rl)
		res.NotifyURL = rt.notifyTargetFor(r, rl.NotifyKind, rl.NotifyURL)
		out = append(out, res)
	}
	rt.annotateSilenced(r.Context(), name, rules, out)
	writeJSON(w, http.StatusOK, out)
}

// handleDeleteAlertRule handles DELETE /api/v1/apps/{name}/alerts/{id}. A rule owned by another app returns 404, so rule IDs cannot be probed across apps.
func (rt *Router) handleDeleteAlertRule(w http.ResponseWriter, r *http.Request) {
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}

	name := r.PathValue("name")
	id := r.PathValue("id")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: delete alert rule: load app failed", err, slog.String("name", name))
		return
	}

	rule, err := rt.alertRules.GetRule(r.Context(), id)
	if errors.Is(err, alerting.ErrRuleNotFound) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete alert rule: load rule failed", err, slog.String("rule_id", id))
		return
	}
	if !rt.alertRuleOwnedByApp(r.Context(), name, svc, rule) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	}

	if !rt.authorizeStoredDatabaseRule(w, r, *rule) {
		return
	}

	if err := rt.alertRules.DeleteRule(r.Context(), id); err != nil {
		rt.internalError(w, "api: delete alert rule failed", err, slog.String("rule_id", id))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ownDatabaseRule records the URL app as owner of a database scoped rule.
func ownDatabaseRule(rule *alerting.Rule, app string) {
	if strings.HasPrefix(rule.ResourceID, dbauthz.ResourcePrefix) {
		rule.OwnerApp = app
	}
}

const domainScopePrefix = "domain:"

// alertScopeFor picks the stored resource_id. domain_traffic_drop may narrow to a domain the URL app
// owns, threshold to a database it links, so the body can never reach another app's resources.
func (rt *Router) alertScopeFor(w http.ResponseWriter, r *http.Request, name string, svc *store.DesiredService, req ruleResource) (string, bool) {
	app := resourceIDForApp(name)
	if db, ok := strings.CutPrefix(req.ResourceID, dbauthz.ResourcePrefix); ok && req.Kind == string(alerting.KindThreshold) {
		return rt.databaseAlertScope(w, r, svc, db)
	}
	if req.Kind != string(alerting.KindDomainTrafficDrop) || strings.TrimSpace(req.ResourceID) == "" {
		return app, true
	}
	if req.ResourceID == app {
		return app, true
	}
	host, ok := strings.CutPrefix(req.ResourceID, domainScopePrefix)
	if !ok || host != strings.ToLower(host) || validateHostname(host) != nil {
		writeError(w, http.StatusBadRequest, "resource_id must be empty or domain:<host> with a lowercase hostname")
		return "", false
	}
	if !rt.domainBelongsTo(r.Context(), svc, host, nil) {
		writeError(w, http.StatusBadRequest, "resource_id domain is not a domain of this app")
		return "", false
	}
	return domainScopePrefix + host, true
}

// alertRuleOwnedByApp accepts the app-wide resource, a database threshold rule the app owns, or a domain_traffic_drop rule scoped to a host the app still owns.
func (rt *Router) alertRuleOwnedByApp(ctx context.Context, name string, svc *store.DesiredService, rule *alerting.Rule) bool {
	if rule.ResourceID == resourceIDForApp(name) || databaseScopedRule(name, *rule) {
		return true
	}
	host, ok := strings.CutPrefix(rule.ResourceID, domainScopePrefix)
	return ok && rule.Kind == alerting.KindDomainTrafficDrop && host != "" && rt.domainBelongsTo(ctx, svc, host, nil)
}

// loadOwnedAlertRule loads the {id} rule of the {name} app. It writes the response on refusal.
func (rt *Router) loadOwnedAlertRule(w http.ResponseWriter, r *http.Request, failed string) (*alerting.Rule, bool) {
	name := r.PathValue("name")
	rule, err := rt.alertRules.GetRule(r.Context(), r.PathValue("id"))
	if errors.Is(err, alerting.ErrRuleNotFound) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, failed, err)
		return nil, false
	}
	if rule.ResourceID == resourceIDForApp(name) {
		return rule, true
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.internalError(w, failed, err)
		return nil, false
	}
	if err != nil || !rt.alertRuleOwnedByApp(r.Context(), name, svc, rule) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return nil, false
	}
	return rule, rt.authorizeStoredDatabaseRule(w, r, *rule)
}

type resourceRulesLister interface {
	ListRulesForResources(ctx context.Context, resourceIDs []string) (map[string][]alerting.Rule, error)
}

// hostRules reads the domain scoped rules of every host at once when the store can.
func (rt *Router) hostRules(ctx context.Context, hosts []string) func(string) []alerting.Rule {
	if lister, ok := rt.alertRules.(resourceRulesLister); ok && len(hosts) > 0 {
		ids := make([]string, len(hosts))
		for i, h := range hosts {
			ids[i] = domainScopePrefix + h
		}
		byID, err := lister.ListRulesForResources(ctx, ids)
		if err == nil {
			return func(h string) []alerting.Rule { return byID[domainScopePrefix+h] }
		}
		rt.logger.Warn("api: list domain alert rules failed", slog.String("error", err.Error()))
	}
	return func(h string) []alerting.Rule {
		rules, err := rt.alertRules.ListRulesForResource(ctx, domainScopePrefix+h)
		if err != nil {
			return nil
		}
		return rules
	}
}

// domainScopedAlertRules returns domain_traffic_drop rules scoped to each host of the app.
func (rt *Router) domainScopedAlertRules(ctx context.Context, svc *store.DesiredService) []alerting.Rule {
	hosts := map[string]bool{}
	for _, d := range svc.Domains {
		hosts[strings.ToLower(d)] = true
	}
	if lister, ok := rt.apps.(serviceEnvironmentDomainStore); ok {
		if sets, err := lister.ListServiceEnvironmentDomains(ctx, svc.Name); err == nil {
			for _, set := range sets {
				for _, d := range set {
					hosts[strings.ToLower(d)] = true
				}
			}
		}
	}
	sorted := make([]string, 0, len(hosts))
	for h := range hosts {
		sorted = append(sorted, h)
	}
	sort.Strings(sorted)
	var out []alerting.Rule
	rulesFor := rt.hostRules(ctx, sorted)
	for _, h := range sorted {
		for _, rl := range rulesFor(h) {
			if rl.Kind == alerting.KindDomainTrafficDrop {
				out = append(out, rl)
			}
		}
	}
	return out
}
