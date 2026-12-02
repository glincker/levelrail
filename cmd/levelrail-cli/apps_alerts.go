// build: eb03ed4eb396

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
)

// runAppsAlerts dispatches "apps alerts <verb> [flags]" to one of
// list/create/delete, the CLI counterpart of internal/api/alerts.go's
// own /api/v1/apps/{name}/alerts routes.
func runAppsAlerts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsAlertsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsAlertsUsage(prog))
		return exitOK
	case "list":
		return runAppsAlertsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "create":
		return runAppsAlertsCreate(prog, args[1:], stdout, stderr, lookupEnv)
	case "update":
		return runAppsAlertsUpdate(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runAppsAlertsDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "slo":
		return runAppsAlertsSLO(prog, args[1:], stdout, stderr, lookupEnv)
	case "template":
		return runAppsAlertsTemplate(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps alerts subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsAlertsUsage(prog))
		return exitUsage
	}
}

func appsAlertsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps alerts list <app> [flags]
  %[1]s apps alerts create <app> --kind threshold --metric METRIC --comparator OP --threshold N [flags]
  %[1]s apps alerts create <app> --kind crashloop --restart-count-threshold N --restart-window DURATION [flags]
  %[1]s apps alerts create <app> --kind cert_expiry [flags]
  %[1]s apps alerts create <app> --kind patch_status [flags]
  %[1]s apps alerts create <app> --kind scheduled_task_failure --scheduled-task-id ID --restart-count-threshold N [flags]
  %[1]s apps alerts create <app> --kind node_disk_space [flags]
  %[1]s apps alerts create <app> --kind node_resource_usage [flags]
  %[1]s apps alerts create <app> --kind node_offline [flags]
  %[1]s apps alerts create <app> --kind domain_health [flags]
  %[1]s apps alerts create <app> --kind control_plane_backup_stale [flags]
  %[1]s apps alerts create <app> --kind log_archive_stale [flags]
  %[1]s apps alerts create <app> --kind backup_missing --backup-resource-kind database --backup-database-name NAME [flags]
  %[1]s apps alerts create <app> --kind backup_missing --backup-resource-kind volume --backup-volume-name NAME [flags]
  %[1]s apps alerts create <app> --kind slo_burn --slo 99.9 [--slo-latency-ms N] [flags]
  %[1]s apps alerts slo <app> [--slo 99.9] [--slo-latency-ms N]
  %[1]s apps alerts template <app> [--profile-type web|worker|database] [--channel ID]
  %[1]s apps alerts update <app> <id> --kind KIND [flags]
  %[1]s apps alerts delete <app> <id> [flags]

Manages an app's alert rules. A threshold rule watches a metric; a
crashloop rule watches container restarts; a cert_expiry rule watches
every certificate on the whole control plane (not just this app's own
domains), a patch_status rule watches every node's pending OS security
patches the same way, a node_disk_space rule watches every node's disk
usage percentage the same way too, and a node_resource_usage rule
watches every node's summed CPU and memory usage the same way as well,
none of the four needing any metric/threshold/restart flags; a
scheduled_task_failure rule watches one of this app's scheduled tasks'
consecutive-failure count (see "apps scheduled-tasks list"), reusing
--restart-count-threshold as that count's threshold. A domain_health rule
watches this app's own configured domains for a DNS check gone bad (a
CNAME repointed away, a record missing entirely), needing no flags
either, though --for-duration optionally debounces a single blip. A
backup_missing rule watches one database's (--backup-database-name) or
one of this app's own volumes' (--backup-volume-name) scheduled backup
cadence and fires once its last successful backup trails that schedule's
own expected interval by more than --for-duration (reused here as the
overdue grace period, default 6h). A control_plane_backup_stale rule
watches the control plane's own newest snapshot platform-wide and fires
once it is older than --for-duration (default 3d); it stays quiet when
scheduled control plane backups are disabled. All ten notify the same
way once they fire.

Run "%[1]s apps alerts <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsAlertsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps alerts list", "print rules as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAlertsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	appName, ok := requireOneArg(fs, stderr, prog, "apps alerts list", "app name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rules, err := client.ListAlertRules(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list alert rules for app %q: %w", appName, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, rules, func() { printAlertRulesTable(stdout, rules) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printAlertRulesTable(out io.Writer, rules []alertRuleResource) {
	if len(rules) == 0 {
		_, _ = fmt.Fprintln(out, "no alert rules")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tKIND\tCONDITION\tENABLED\tFIRING")
	for _, r := range rules {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%t\t%t\n", r.ID, r.Name, r.Kind, alertRuleCondition(r), r.Enabled, r.Firing)
	}
	_ = tw.Flush()
}

// alertRuleCondition summarizes what r actually watches, one line per
// kind, matching the web dashboard's own AlertRulesPanel.tsx
// formatCondition.
func alertRuleCondition(r alertRuleResource) string {
	switch r.Kind {
	case "threshold":
		cond := fmt.Sprintf("%s %s %g", r.Metric, r.Comparator, r.Threshold)
		if r.ForDuration != "" {
			cond += " for " + r.ForDuration
		}
		return cond
	case "oom_killed":
		return fmt.Sprintf("%d kernel out-of-memory kills in %s", r.RestartCountThreshold, r.RestartWindow)
	case "crashloop":
		return fmt.Sprintf("%d restarts in %s", r.RestartCountThreshold, r.RestartWindow)
	case "cert_expiry":
		return "any certificate expiring soon or expired (platform-wide)"
	case "patch_status":
		return "any node over its pending security-patch threshold (platform-wide)"
	case "node_offline":
		return "any node offline (platform-wide)"
	case "node_cert_expiring":
		return "any node's agent certificate close to expiry or expired (platform-wide)"
	case "node_disk_space":
		return "any node over its disk-usage percentage threshold (platform-wide)"
	case "node_resource_usage":
		return "any node over its summed CPU or memory threshold (platform-wide)"
	case "node_cpu":
		return "any node over its CPU percent for the sustained interval count (platform-wide, per-node overrides apply)"
	case "node_memory":
		return "any node over its memory percent for the sustained interval count (platform-wide, per-node overrides apply)"
	case "scheduled_task_failure":
		return fmt.Sprintf("task %s fails %d runs in a row", r.ScheduledTaskID, r.RestartCountThreshold)
	case "control_plane_backup_stale":
		return "the control plane's newest self-backup snapshot older than its age limit (platform-wide)"
	case "advisory_match":
		return "a running image matching a feed advisory at or above the alerts.advisory_min_severity setting, when alerts.advisory_notify is on (platform-wide)"
	case "vuln_new_critical":
		return "a running release with critical findings its deploy-time scan did not have, found by the scheduled rescan when supply_chain.rescan_hours is set (platform-wide)"
	case "app_unhealthy":
		return "an app container failing its liveness probe past the failure threshold (platform-wide, or one app with a service: resource)"
	case "volume_usage":
		return "any volume at or above the volumes.usage_alert_percent setting (platform-wide)"
	case "log_archive_stale":
		return "a log archive policy failed or has not succeeded within its age limit (platform-wide)"
	case "export_behind":
		return "an export destination (audit or log sink) failing with no delivery within its limit (platform-wide)"
	case "backup_copy_behind":
		return "a backup missing from the second destination past its lag limit (platform-wide)"
	case "backup_size_anomaly":
		return "the newest backup far smaller than the ones before it, set by the backup.size_anomaly_percent setting (platform-wide)"
	case "deploy_duration_regression":
		return "an app's build or deploy p50 grown past the alerts.duration_regression_percent setting over its own baseline, naming the stage (platform-wide)"
	case "slo_burn":
		return describeSLO(r.SLO)
	case "domain_health":
		return "any of this app's own domains not resolving correctly or pointing elsewhere"
	case "backup_missing":
		target := r.BackupDatabaseName
		if r.BackupResourceKind == "volume" {
			target = r.BackupServiceName + "/" + r.BackupVolumeName
		}
		grace := r.ForDuration
		if grace == "" {
			grace = "6h (default)"
		}
		return fmt.Sprintf("%s has no successful backup within its schedule plus %s", target, grace)
	default:
		return trafficAlertCondition(r)
	}
}

func appsAlertsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps alerts list <app> [flags]

Lists an app's alert rules, including disabled ones.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print rules as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// Split out of runAppsAlertsCreate to keep its cognitive complexity under the lint limit.
func validateAppsAlertsCreateKind(kind, metric, comparator string, restartCountThreshold int, restartWindow, scheduledTaskID, backupResourceKind, backupDatabaseName, backupVolumeName string) error {
	switch kind {
	case "threshold":
		if metric == "" {
			return newValidationError("--metric is required for --kind threshold")
		}
		if comparator == "" {
			return newValidationError("--comparator is required for --kind threshold")
		}
	case "crashloop", "oom_killed":
		if restartCountThreshold <= 0 {
			return newValidationError("--restart-count-threshold must be a positive integer for --kind %s", kind)
		}
		if restartWindow == "" {
			return newValidationError("--restart-window is required for --kind %s", kind)
		}
	case "cert_expiry", "patch_status", "node_disk_space", "node_resource_usage", "node_cpu", "node_memory", "node_offline", "node_cert_expiring":
		// These kinds watch platform-wide resources, so no app-specific flags apply.
	case "scheduled_task_failure":
		if scheduledTaskID == "" {
			return newValidationError("--scheduled-task-id is required for --kind scheduled_task_failure")
		}
		if restartCountThreshold <= 0 {
			return newValidationError("--restart-count-threshold must be a positive integer for --kind scheduled_task_failure")
		}
	case "control_plane_backup_stale":
		// Platform-wide; --for-duration optionally overrides the 3d age limit.
	case "log_archive_stale":
		// Platform-wide; --for-duration optionally overrides the per-policy age limit.
	case "export_behind":
		// Platform-wide; --for-duration optionally overrides the 15m limit.
	case "backup_copy_behind":
		// Platform-wide; --for-duration optionally overrides APP_BACKUP_COPY_LAG_ALERT.
	case "audit_chain_broken":
		// Platform-wide; fires while the newest scheduled audit chain verification found a break.
	case "backup_size_anomaly":
		// Platform-wide; the ratio comes from the backup.size_anomaly_percent setting.
	case "deploy_duration_regression":
		// Platform-wide; the ratio comes from the alerts.duration_regression_* settings.
	case "slo_burn":
		// --slo is validated by sloFlags.apply.
	case "domain_health", "cert_expiring", "cert_renewal_stalled", "domain_not_resolving", "domain_traffic_drop", "parked_domain_cert_expiry", "domain_registration_expiry":
		// No required flags; see trafficAlertCondition for what each watches.
	case "backup_missing":
		switch backupResourceKind {
		case "database":
			if backupDatabaseName == "" {
				return newValidationError("--backup-database-name is required for --kind backup_missing --backup-resource-kind database")
			}
		case "volume":
			if backupVolumeName == "" {
				return newValidationError("--backup-volume-name is required for --kind backup_missing --backup-resource-kind volume")
			}
		default:
			return newValidationError("--backup-resource-kind must be \"database\" or \"volume\" for --kind backup_missing")
		}
	case "":
		return newValidationError("--kind is required (threshold, crashloop, cert_expiry, cert_expiring, cert_renewal_stalled, patch_status, scheduled_task_failure, node_disk_space, node_resource_usage, domain_health, domain_not_resolving, domain_traffic_drop, parked_domain_cert_expiry, domain_registration_expiry, backup_missing, node_offline, node_cert_expiring, control_plane_backup_stale, log_archive_stale, export_behind, backup_copy_behind, audit_chain_broken, backup_size_anomaly, deploy_duration_regression, or slo_burn)")
	default:
		return newValidationError("--kind %q is not valid: must be threshold, crashloop, cert_expiry, cert_expiring, cert_renewal_stalled, patch_status, scheduled_task_failure, node_disk_space, node_resource_usage, domain_health, domain_not_resolving, domain_traffic_drop, parked_domain_cert_expiry, domain_registration_expiry, backup_missing, node_offline, node_cert_expiring, control_plane_backup_stale, log_archive_stale, export_behind, backup_copy_behind, audit_chain_broken, backup_size_anomaly, deploy_duration_regression, or slo_burn", kind)
	}
	return nil
}

// registerBackupMissingFlags wires up the three --backup-* flags shared,
// flag for flag, by "apps alerts create" and "apps alerts update".
func registerBackupMissingFlags(fs *flag.FlagSet) (resourceKind, databaseName, volumeName *string) {
	var rk, db, vol string
	fs.StringVar(&rk, "backup-resource-kind", "", "\"database\" or \"volume\" (--kind backup_missing only, required for that kind)")
	fs.StringVar(&db, "backup-database-name", "", "which database to watch (--kind backup_missing --backup-resource-kind database only, required for that combination; see \"databases list\")")
	fs.StringVar(&vol, "backup-volume-name", "", "which of this app's own volumes to watch (--kind backup_missing --backup-resource-kind volume only, required for that combination)")
	return &rk, &db, &vol
}

// Shared by create and update so both resolve the volume's owning service the same way.
type backupMissingRequestFields struct {
	ResourceKind, DatabaseName, ServiceName, VolumeName string
}

func resolveBackupMissingRequestFields(kind, appName, backupResourceKind, backupDatabaseName, backupVolumeName string) backupMissingRequestFields {
	if kind != "backup_missing" {
		return backupMissingRequestFields{}
	}
	fields := backupMissingRequestFields{ResourceKind: backupResourceKind, DatabaseName: backupDatabaseName}
	if backupResourceKind == "volume" {
		// A volume's owning service is always this same app in this
		// codebase's single-service-per-app model, so there is no
		// separate --backup-service-name flag to set.
		fields.ServiceName = appName
		fields.VolumeName = backupVolumeName
	}
	return fields
}

func runAppsAlertsCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps alerts create", "print the created rule as JSON to stdout and nothing else", stderr)
	var (
		name, kind, metric, comparator, forDuration string
		threshold                                   float64
		restartCountThreshold                       int
		restartWindow                               string
		scheduledTaskID                             string
		channelID, notifyURL, notifyKind            string
		disabled                                    bool
	)
	fs.StringVar(&name, "name", "", "display name for the rule (required)")
	fs.StringVar(&kind, "kind", "", "rule kind: threshold, crashloop, cert_expiry, cert_expiring, cert_renewal_stalled, patch_status, scheduled_task_failure, node_disk_space, node_resource_usage, domain_health, domain_not_resolving, domain_traffic_drop, parked_domain_cert_expiry, domain_registration_expiry, backup_missing, node_offline, node_cert_expiring, control_plane_backup_stale, log_archive_stale, export_behind, backup_copy_behind, audit_chain_broken, backup_size_anomaly, deploy_duration_regression, slo_burn (required)")
	fs.StringVar(&metric, "metric", "", "metric name (--kind threshold only, required for that kind)")
	fs.StringVar(&comparator, "comparator", "", "one of >, <, >=, <= (--kind threshold only, required for that kind)")
	fs.Float64Var(&threshold, "threshold", 0, "threshold value (--kind threshold), or days for --kind cert_expiring (default 14)")
	fs.StringVar(&forDuration, "for-duration", "", "how long the condition must hold before firing, e.g. \"2m\" (--kind threshold or domain_health only, optional); for --kind backup_missing, the overdue grace period past the schedule's own expected interval, e.g. \"6h\" (optional, defaults to 6h)")
	fs.IntVar(&restartCountThreshold, "restart-count-threshold", 0, "restart count (--kind crashloop) or consecutive-failure count (--kind scheduled_task_failure) that triggers firing, required for both kinds")
	fs.StringVar(&restartWindow, "restart-window", "", "time window restarts are counted in, e.g. \"5m\" (--kind crashloop only, required for that kind)")
	fs.StringVar(&scheduledTaskID, "scheduled-task-id", "", "which of this app's scheduled tasks to watch (--kind scheduled_task_failure only, required for that kind; see \"apps scheduled-tasks list\")")
	backupResourceKindP, backupDatabaseNameP, backupVolumeNameP := registerBackupMissingFlags(fs)
	fs.StringVar(&channelID, "channel-id", "", "attach an already-connected notification channel (see \"channels list\")")
	fs.StringVar(&notifyURL, "notify-url", "", "legacy alternative to --channel-id: a raw webhook URL/destination")
	fs.StringVar(&notifyKind, "notify-kind", "", "legacy alternative to --channel-id: generic, slack, discord, telegram, email, pushover, pagerduty, teams, resend, ntfy, gotify, mattermost, lark, rocketchat, opsgenie, webex, googlechat, matrix, zulip")
	fs.BoolVar(&disabled, "disabled", false, "create the rule disabled (default: enabled)")
	noise := registerAlertNoiseFlags(fs)
	slo := registerSLOFlags(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAlertsCreateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	appName, ok := requireOneArg(fs, stderr, prog, "apps alerts create", "app name")
	if !ok {
		return exitUsage
	}

	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if err := validateAppsAlertsCreateKind(kind, metric, comparator, restartCountThreshold, restartWindow, scheduledTaskID, *backupResourceKindP, *backupDatabaseNameP, *backupVolumeNameP); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	backupFields := resolveBackupMissingRequestFields(kind, appName, *backupResourceKindP, *backupDatabaseNameP, *backupVolumeNameP)
	req := createAlertRuleRequest{
		Name: name, Kind: kind, Metric: metric, Comparator: comparator, Threshold: threshold, ForDuration: forDuration,
		RestartCountThreshold: restartCountThreshold, RestartWindow: restartWindow, ScheduledTaskID: scheduledTaskID,
		ChannelID: channelID, NotifyURL: notifyURL, NotifyKind: notifyKind,
		Enabled:            !disabled,
		BackupResourceKind: backupFields.ResourceKind, BackupDatabaseName: backupFields.DatabaseName,
		BackupServiceName: backupFields.ServiceName, BackupVolumeName: backupFields.VolumeName,
	}

	if err := noise.apply(&req); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := slo.apply(kind, &req); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	created, err := client.CreateAlertRule(context.Background(), appName, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create alert rule for app %q: %w", appName, err))
	}

	for _, w := range created.Warnings {
		_, _ = fmt.Fprintf(stderr, "warning: %s (see %q and --channel-id)\n", w, prog+" channels list")
	}
	if err := renderResult(stdout, of.Format, of.Query, created, func() {
		_, _ = fmt.Fprintf(stdout, "alert rule %q (id %s, kind %s) created for app %q\n", created.Name, created.ID, created.Kind, appName)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func appsAlertsCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps alerts create <app> --name NAME --kind threshold --metric METRIC --comparator OP --threshold N [flags]
  %[1]s apps alerts create <app> --name NAME --kind crashloop --restart-count-threshold N --restart-window DURATION [flags]
  %[1]s apps alerts create <app> --name NAME --kind cert_expiry [flags]
  %[1]s apps alerts create <app> --name NAME --kind patch_status [flags]
  %[1]s apps alerts create <app> --name NAME --kind scheduled_task_failure --scheduled-task-id ID --restart-count-threshold N [flags]
  %[1]s apps alerts create <app> --name NAME --kind node_disk_space [flags]
  %[1]s apps alerts create <app> --name NAME --kind node_resource_usage [flags]
  %[1]s apps alerts create <app> --name NAME --kind domain_health [flags]
  %[1]s apps alerts create <app> --name NAME --kind control_plane_backup_stale [flags]
  %[1]s apps alerts create <app> --name NAME --kind log_archive_stale [flags]
  %[1]s apps alerts create <app> --name NAME --kind backup_missing --backup-resource-kind database --backup-database-name NAME [flags]
  %[1]s apps alerts create <app> --name NAME --kind backup_missing --backup-resource-kind volume --backup-volume-name NAME [flags]

Creates a new alert rule for <app>. cert_expiry, patch_status,
node_disk_space, and node_resource_usage rules are platform-wide
(cert_expiry watches every certificate on the control plane, patch_status
watches every node's pending OS security patches, node_disk_space watches
every node's disk usage percentage, node_resource_usage watches every
node's summed CPU and memory usage, none limited to <app>'s own domains
or workloads); <app> only decides where the rule shows up in "apps alerts
list", not what it evaluates. A scheduled_task_failure rule watches one
of <app>'s own scheduled tasks (--scheduled-task-id must belong to
<app>; see "apps scheduled-tasks list") and fires once it has failed
--restart-count-threshold runs in a row. A domain_health rule watches
every domain currently configured on <app> itself and fires if any of
them stops resolving correctly or starts pointing elsewhere. A
backup_missing rule watches one database (platform-wide, like
cert_expiry above, not limited to <app>; --backup-database-name, see
"databases list") or one of <app>'s own volumes
(--backup-volume-name; the schedule must already exist, see
"app-volume-backups schedule set") and fires once its last successful
backup trails that schedule's own expected interval by more than
--for-duration (the overdue grace period here, default 6h if omitted).

Flags:
  --name string                        display name for the rule (required)
  --kind string                        threshold, crashloop, cert_expiry, cert_expiring, cert_renewal_stalled, patch_status, scheduled_task_failure, node_disk_space, node_resource_usage, domain_health, domain_not_resolving, domain_traffic_drop, parked_domain_cert_expiry, domain_registration_expiry, backup_missing, node_offline, node_cert_expiring, control_plane_backup_stale, log_archive_stale, export_behind, backup_copy_behind, audit_chain_broken, backup_size_anomaly, deploy_duration_regression, or slo_burn (required)
  --metric string                      metric name (--kind threshold only)
  --comparator string                  >, <, >=, or <= (--kind threshold only)
  --threshold float                    threshold value (--kind threshold only)
  --for-duration string                how long the condition must hold before firing, e.g. "2m" (--kind threshold or domain_health); overdue grace period, e.g. "6h" (--kind backup_missing, default 6h); max snapshot age (--kind control_plane_backup_stale, default 3d); max time since a successful archive (--kind log_archive_stale, default 3 intervals, at least 2h); max time without a delivery (--kind export_behind, default 15m)
  --slo float                          SLO target percentage of good requests, e.g. 99.9 (--kind slo_burn, required for it)
  --slo-latency-ms float               make the SLO a latency SLO: good means finishing within this many ms (--kind slo_burn)
  --restart-count-threshold int        restart count (--kind crashloop) or consecutive-failure count (--kind scheduled_task_failure) that triggers firing
  --restart-window string              time window restarts are counted in, e.g. "5m" (--kind crashloop only)
  --scheduled-task-id string           which of <app>'s scheduled tasks to watch (--kind scheduled_task_failure only)
  --backup-resource-kind string        "database" or "volume" (--kind backup_missing only)
  --backup-database-name string        which database to watch (--kind backup_missing --backup-resource-kind database only)
  --backup-volume-name string          which of <app>'s own volumes to watch (--kind backup_missing --backup-resource-kind volume only)
  --channel-id string                  attach an already-connected notification channel
  --notify-url string                  legacy alternative to --channel-id
  --notify-kind string                 legacy alternative to --channel-id
  --disabled                           create the rule disabled (default: enabled)
`+alertNoiseFlagsUsage+`  --token string                       API token (default: %[2]s env var, then the credentials file)
  --api-url string                    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string                    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                                 print the created rule as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// Full replace: every field the rule keeps must be passed again, there is no partial update.
func runAppsAlertsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps alerts update", "print the updated rule as JSON to stdout and nothing else", stderr)
	var (
		name, kind, metric, comparator, forDuration string
		threshold                                   float64
		restartCountThreshold                       int
		restartWindow                               string
		scheduledTaskID                             string
		channelID, notifyURL, notifyKind            string
		disabled                                    bool
	)
	fs.StringVar(&name, "name", "", "display name for the rule (required)")
	fs.StringVar(&kind, "kind", "", "rule kind: threshold, crashloop, cert_expiry, cert_expiring, cert_renewal_stalled, patch_status, scheduled_task_failure, node_disk_space, node_resource_usage, domain_health, domain_not_resolving, domain_traffic_drop, parked_domain_cert_expiry, domain_registration_expiry, backup_missing, node_offline, node_cert_expiring, control_plane_backup_stale, log_archive_stale, export_behind, backup_copy_behind, audit_chain_broken, backup_size_anomaly, deploy_duration_regression, slo_burn (required)")
	fs.StringVar(&metric, "metric", "", "metric name (--kind threshold only, required for that kind)")
	fs.StringVar(&comparator, "comparator", "", "one of >, <, >=, <= (--kind threshold only, required for that kind)")
	fs.Float64Var(&threshold, "threshold", 0, "threshold value (--kind threshold), or days for --kind cert_expiring (default 14)")
	fs.StringVar(&forDuration, "for-duration", "", "how long the condition must hold before firing, e.g. \"2m\" (--kind threshold or domain_health only, optional); for --kind backup_missing, the overdue grace period, e.g. \"6h\" (optional, defaults to 6h)")
	fs.IntVar(&restartCountThreshold, "restart-count-threshold", 0, "restart count (--kind crashloop) or consecutive-failure count (--kind scheduled_task_failure) that triggers firing, required for both kinds")
	fs.StringVar(&restartWindow, "restart-window", "", "time window restarts are counted in, e.g. \"5m\" (--kind crashloop only, required for that kind)")
	fs.StringVar(&scheduledTaskID, "scheduled-task-id", "", "which of this app's scheduled tasks to watch (--kind scheduled_task_failure only, required for that kind; see \"apps scheduled-tasks list\")")
	backupResourceKindP, backupDatabaseNameP, backupVolumeNameP := registerBackupMissingFlags(fs)
	fs.StringVar(&channelID, "channel-id", "", "attach an already-connected notification channel (see \"channels list\")")
	fs.StringVar(&notifyURL, "notify-url", "", "legacy alternative to --channel-id: a raw webhook URL/destination")
	fs.StringVar(&notifyKind, "notify-kind", "", "legacy alternative to --channel-id: generic, slack, discord, telegram, email, pushover, pagerduty, teams, resend, ntfy, gotify, mattermost, lark, rocketchat, opsgenie, webex, googlechat, matrix, zulip")
	fs.BoolVar(&disabled, "disabled", false, "leave the rule disabled (default: enabled)")
	noise := registerAlertNoiseFlags(fs)
	slo := registerSLOFlags(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAlertsUpdateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, argsOK := requireArgs(fs, stderr, prog, "apps alerts update", "an app name and a rule id", 2)
	if !argsOK {
		return exitUsage
	}
	appName, id := rest[0], rest[1]

	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if err := validateAppsAlertsCreateKind(kind, metric, comparator, restartCountThreshold, restartWindow, scheduledTaskID, *backupResourceKindP, *backupDatabaseNameP, *backupVolumeNameP); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	backupFields := resolveBackupMissingRequestFields(kind, appName, *backupResourceKindP, *backupDatabaseNameP, *backupVolumeNameP)
	req := updateAlertRuleRequest{
		Name: name, Kind: kind, Metric: metric, Comparator: comparator, Threshold: threshold, ForDuration: forDuration,
		RestartCountThreshold: restartCountThreshold, RestartWindow: restartWindow, ScheduledTaskID: scheduledTaskID,
		ChannelID: channelID, NotifyURL: notifyURL, NotifyKind: notifyKind,
		Enabled:            !disabled,
		BackupResourceKind: backupFields.ResourceKind, BackupDatabaseName: backupFields.DatabaseName,
		BackupServiceName: backupFields.ServiceName, BackupVolumeName: backupFields.VolumeName,
	}

	if err := noise.apply(&req); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := slo.apply(kind, &req); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	updated, err := client.UpdateAlertRule(context.Background(), appName, id, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update alert rule %q for app %q: %w", id, appName, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, updated, func() {
		_, _ = fmt.Fprintf(stdout, "alert rule %q (id %s, kind %s) updated for app %q\n", updated.Name, updated.ID, updated.Kind, appName)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func appsAlertsUpdateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps alerts update <app> <id> --name NAME --kind threshold --metric METRIC --comparator OP --threshold N [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind crashloop --restart-count-threshold N --restart-window DURATION [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind cert_expiry [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind patch_status [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind scheduled_task_failure --scheduled-task-id ID --restart-count-threshold N [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind node_disk_space [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind node_resource_usage [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind domain_health [flags]
  %[1]s apps alerts update <app> <id> --name NAME --kind backup_missing --backup-resource-kind database --backup-database-name NAME [flags]

Fully replaces an existing alert rule's configuration: every flag you
want kept must be passed again on this call, the same convention
"registry-credentials update" uses. Fixing a typo'd --notify-url or
adjusting a --threshold no longer requires deleting and recreating the
rule (which would also drop its notification delivery history). Accepts
the exact same flags as "apps alerts create"; see that command's own
help for what each kind needs.

Flags:
  --name string                        display name for the rule (required)
  --kind string                        threshold, crashloop, cert_expiry, cert_expiring, cert_renewal_stalled, patch_status, scheduled_task_failure, node_disk_space, node_resource_usage, domain_health, domain_not_resolving, domain_traffic_drop, parked_domain_cert_expiry, domain_registration_expiry, backup_missing, node_offline, node_cert_expiring, control_plane_backup_stale, log_archive_stale, export_behind, backup_copy_behind, audit_chain_broken, backup_size_anomaly, deploy_duration_regression, or slo_burn (required)
  --metric string                      metric name (--kind threshold only)
  --comparator string                  >, <, >=, or <= (--kind threshold only)
  --threshold float                    threshold value (--kind threshold only)
  --for-duration string                how long the condition must hold before firing, e.g. "2m" (--kind threshold or domain_health); overdue grace period (--kind backup_missing, default 6h); max snapshot age (--kind control_plane_backup_stale, default 3d); max time since a successful archive (--kind log_archive_stale, default 3 intervals, at least 2h); max time without a delivery (--kind export_behind, default 15m)
  --slo float                          SLO target percentage of good requests, e.g. 99.9 (--kind slo_burn, required for it)
  --slo-latency-ms float               make the SLO a latency SLO: good means finishing within this many ms (--kind slo_burn)
  --restart-count-threshold int        restart count (--kind crashloop) or consecutive-failure count (--kind scheduled_task_failure) that triggers firing
  --restart-window string              time window restarts are counted in, e.g. "5m" (--kind crashloop only)
  --scheduled-task-id string           which of <app>'s scheduled tasks to watch (--kind scheduled_task_failure only)
  --backup-resource-kind string        "database" or "volume" (--kind backup_missing only)
  --backup-database-name string        which database to watch (--kind backup_missing --backup-resource-kind database only)
  --backup-volume-name string          which of <app>'s own volumes to watch (--kind backup_missing --backup-resource-kind volume only)
  --channel-id string                  attach an already-connected notification channel
  --notify-url string                  legacy alternative to --channel-id
  --notify-kind string                 legacy alternative to --channel-id
  --disabled                           leave the rule disabled (default: enabled)
`+alertNoiseFlagsUsage+`  --token string                       API token (default: %[2]s env var, then the credentials file)
  --api-url string                    control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string                    named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                                 print the updated rule as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsAlertsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps alerts delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsAlertsDeleteUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, argsOK := requireArgs(fs, stderr, prog, "apps alerts delete", "an app name and a rule id", 2)
	if !argsOK {
		return exitUsage
	}
	appName, id := rest[0], rest[1]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.DeleteAlertRule(context.Background(), appName, id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete alert rule %q for app %q: %w", id, appName, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "alert rule %q deleted\n", id)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func appsAlertsDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps alerts delete <app> <id> [flags]

Deletes one of <app>'s alert rules.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {"deleted": true} as JSON to stdout on success, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
