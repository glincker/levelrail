package alerting

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultRuleResource is the ResourceID of every seeded rule; they are platform-wide, not tied to an app.
const DefaultRuleResource = "platform"

const defaultRulePrefix = "default-"

// DefaultCertExpiryDays are the escalating lead times, in days, for the seeded cert_expiry rules.
var DefaultCertExpiryDays = []int{14, 7, 3, 1}

// DefaultsConfig tunes which default rules are seeded.
type DefaultsConfig struct {
	CertExpiryDays []int
	// MonitorsEnabled adds the monitor_down default; the monitor engine is off unless APP_MONITORS_ENABLED is true.
	MonitorsEnabled bool
	// CrashloopRestarts and ErrorRatePercent seed the stored thresholds; live settings override them at evaluation.
	CrashloopRestarts int
	ErrorRatePercent  int
}

// DefaultsConfigFromEnv reads APP_DEFAULT_ALERT_CERT_DAYS (comma-separated days, e.g. "14,7,3,1"); bad or empty input keeps the defaults.
func DefaultsConfigFromEnv(lookup func(string) string) DefaultsConfig {
	cfg := DefaultsConfig{CertExpiryDays: DefaultCertExpiryDays, CrashloopRestarts: 3, ErrorRatePercent: 5}
	if n, err := strconv.Atoi(strings.TrimSpace(lookup("APP_ALERTS_DEFAULT_CRASHLOOP_RESTARTS"))); err == nil && n >= 2 {
		cfg.CrashloopRestarts = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(lookup("APP_ALERTS_DEFAULT_5XX_PERCENT"))); err == nil && n >= 1 && n <= 100 {
		cfg.ErrorRatePercent = n
	}
	if days := parseDays(lookup("APP_DEFAULT_ALERT_CERT_DAYS")); len(days) > 0 {
		cfg.CertExpiryDays = days
	}
	cfg.MonitorsEnabled = strings.EqualFold(strings.TrimSpace(lookup("APP_MONITORS_ENABLED")), "true")
	return cfg
}

func parseDays(raw string) []int {
	var out []int
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n <= 0 {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// DefaultRuleSpec is one rule the seeder creates once; Key is stable and doubles as the rule ID.
type DefaultRuleSpec struct {
	Key  string
	Rule Rule
}

// DefaultRuleSpecs lists the rules seeded on first boot. Only kinds the engine already evaluates are used.
func DefaultRuleSpecs(cfg DefaultsConfig) []DefaultRuleSpec {
	days := append([]int(nil), cfg.CertExpiryDays...)
	if len(days) == 0 {
		days = DefaultCertExpiryDays
	}
	sort.Sort(sort.Reverse(sort.IntSlice(days)))

	var specs []DefaultRuleSpec
	for i, d := range days {
		sev := SeverityWarning
		switch {
		case i == 0:
			sev = SeverityInfo
		case d <= 3:
			sev = SeverityCritical
		}
		specs = append(specs, DefaultRuleSpec{Key: fmt.Sprintf("%scert-expiry-%dd", defaultRulePrefix, d), Rule: Rule{
			Name: fmt.Sprintf("Certificate expires within %d days", d), Kind: KindCertExpiry,
			ForDuration: time.Duration(d) * 24 * time.Hour, Severity: sev,
		}})
	}

	platform := []struct {
		key, name string
		kind      Kind
		severity  string
	}{
		{"docker-log-hazards", "Docker log rotation conflict or stuck log readers", KindDockerLogHazard, SeverityWarning},
		{"cert-write-failing", "Certificate storage writes are failing", KindCertWriteFailing, SeverityCritical},
		{"cert-served-mismatch", "A host serves an unexpected certificate", KindCertServedMismatch, SeverityWarning},
		{"secret-ref-failing", "A secret reference does not resolve", KindSecretRefFailing, SeverityWarning},
		{"secret-expiring", "An app secret is near its expiry date", KindSecretExpiring, SeverityWarning},
		{"audit-chain-broken", "Audit log chain is broken", KindAuditChainBroken, SeverityCritical},
		{"reconciler-lagging", "A reconciler is lagging", KindReconcilerLagging, SeverityWarning},
		{"restore-drill-failed", "Restore drill failed", KindRestoreDrillFailed, SeverityCritical},
		{"control-plane-backup-stale", "Control plane backup is stale", KindControlPlaneBackupStale, SeverityWarning},
		{"node-offline", "Node offline", KindNodeOffline, SeverityCritical},
		{"mesh-link-down", "Private link between servers is down", KindMeshLinkDown, SeverityWarning},
		{"node-disk-space", "Node disk space critical", KindNodeDiskSpace, SeverityCritical},
		{"node-memory", "A server is running out of memory", KindNodeMemory, SeverityWarning},
		{"email-delivery-failing", "Outbound email is failing", KindEmailDeliveryFailing, SeverityWarning},
		{"database-query-watch", "A watched database query condition holds", KindQueryWatch, SeverityWarning},
		{"cleanup-failing", "Data cleanup is failing", KindCleanupFailing, SeverityWarning},
		{"ups-on-battery", "Running on UPS battery", KindUPSOnBattery, SeverityWarning},
		{"node-cert-expiring", "Node certificate expiring", KindNodeCertExpiring, SeverityWarning},
		{"backup-copy-behind", "Backup copy is behind", KindBackupCopyBehind, SeverityWarning},
		{"backup-size-anomaly", "A backup is far smaller than usual", KindBackupSizeAnomaly, SeverityWarning},
		{"backup-duration", "A backup is taking far longer than usual", KindBackupDuration, SeverityWarning},
		{"replica-lag", "A database read copy is behind", KindReplicaLag, SeverityWarning},
		{"cost-anomaly", "Daily cost far above the usual", KindCostAnomaly, SeverityWarning},
		{"export-behind", "Export destination failing", KindExportBehind, SeverityWarning},
		{"registry-refresh-failing", "Registry credential refresh failing", KindRegistryRefreshFailing, SeverityWarning},
		{"log-archive-stale", "Log archive failing", KindLogArchiveStale, SeverityWarning},
		{"backup-failed", "A database backup failed", KindBackupFailed, SeverityCritical},
		{"deploy-failed", "A deploy failed", KindDeployFailed, SeverityWarning},
		{"app-unhealthy", "An app is failing its health check", KindAppUnhealthy, SeverityWarning},
		{"database-down", "A database is down", KindDatabaseDown, SeverityCritical},
		{"database-backup-stale", "A database backup is stale", KindDatabaseBackupStale, SeverityWarning},
		{"database-crash-loop", "A database is crash looping", KindDatabaseCrashLoop, SeverityCritical},
		{"database-disk-growth", "A database disk will fill soon", KindDatabaseDiskGrowth, SeverityWarning},
		{"database-disk-growth-critical", "A database disk is about to fill", KindDatabaseDiskGrowth, SeverityCritical},
		{"database-connections-saturated", "A database is running out of connections", KindDatabaseConnectionsSaturated, SeverityWarning},
		{"database-backup-missing", "A database has no recent backup", KindDatabaseBackupMissing, SeverityWarning},
		{"database-cache-hit-low", "A database cache hit ratio is low", KindDatabaseCacheHitLow, SeverityWarning},
		{"database-long-queries", "A database has long running queries", KindDatabaseLongQueries, SeverityWarning},
		{"volume-usage", "An app volume needs attention", KindVolumeUsage, SeverityWarning},
	}
	if cfg.MonitorsEnabled {
		platform = append(platform, struct {
			key, name string
			kind      Kind
			severity  string
		}{"monitor-down", "An uptime monitor is down", KindMonitorDown, SeverityCritical}, struct {
			key, name string
			kind      Kind
			severity  string
		}{"monitor-unknown", "An uptime monitor cannot be judged", KindMonitorUnknown, SeverityWarning})
	}
	restarts, pct := cfg.CrashloopRestarts, cfg.ErrorRatePercent
	if restarts < 2 {
		restarts = 3
	}
	if pct < 1 || pct > 100 {
		pct = 5
	}
	specs = append(specs,
		DefaultRuleSpec{Key: DefaultCrashloopRuleID, Rule: Rule{
			Name: "An app is crash looping", Kind: KindCrashloop, Severity: SeverityCritical,
			RestartCountThreshold: restarts, RestartWindow: 10 * time.Minute,
		}},
		DefaultRuleSpec{Key: DefaultErrorRateRuleID, Rule: Rule{
			Name: "An app is returning many 5xx errors", Kind: KindThreshold, Severity: SeverityWarning,
			Metric: MetricRequestErrorRate5xxPct, Comparator: GreaterOrEqual, Threshold: float64(pct), ForDuration: 5 * time.Minute,
		}},
	)
	// Zero threshold and window follow the live CPU alert settings.
	for _, c := range []struct{ key, name, signal, severity string }{
		{"cpu-host", "Host CPU is busy for a long time", CPUSignalHostBusy, SeverityWarning},
		{"cpu-steal", "CPU steal is high (provider throttling or oversold host)", CPUSignalHostSteal, SeverityWarning},
		{"cpu-container", "A container is burning CPU", CPUSignalContainer, SeverityWarning},
		{"cpu-platform", "The control plane or dockerd is burning CPU", CPUSignalPlatform, SeverityWarning},
	} {
		specs = append(specs, DefaultRuleSpec{Key: defaultRulePrefix + c.key, Rule: Rule{Name: c.name, Kind: KindCPUPressure, Metric: c.signal, Severity: c.severity}})
	}
	for _, p := range platform {
		specs = append(specs, DefaultRuleSpec{Key: defaultRulePrefix + p.key, Rule: Rule{Name: p.name, Kind: p.kind, Severity: p.severity}})
	}
	return specs
}

// SeedDefaults creates each missing default rule once. A seed key is recorded after its rule exists, so
// operator edits, disables and deletes are never undone, and a crash between the two steps heals on the next call.
func (db *DB) SeedDefaults(ctx context.Context, cfg DefaultsConfig) error {
	var errs []error
	for _, spec := range DefaultRuleSpecs(cfg) {
		if err := db.seedOne(ctx, spec); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (db *DB) seedOne(ctx context.Context, spec DefaultRuleSpec) error {
	var seeded int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_default_seeds WHERE key = ?`, spec.Key).Scan(&seeded); err != nil {
		return fmt.Errorf("alerting: read default seed %q: %w", spec.Key, err)
	}
	if seeded > 0 {
		return nil
	}
	_, err := db.GetRule(ctx, spec.Key)
	switch {
	case errors.Is(err, ErrRuleNotFound):
		r := spec.Rule
		r.ID, r.ResourceID, r.Enabled = spec.Key, DefaultRuleResource, true
		covered, err := db.coveredByOperator(ctx, r)
		if err != nil {
			return fmt.Errorf("alerting: seed default rule %q: %w", spec.Key, err)
		}
		r.Enabled = !covered
		if err := db.SaveRule(ctx, r); err != nil {
			return fmt.Errorf("alerting: seed default rule %q: %w", spec.Key, err)
		}
	case err != nil:
		return fmt.Errorf("alerting: seed default rule %q: %w", spec.Key, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO alert_default_seeds (key, rule_id, seeded_at) VALUES (?, ?, ?)`,
		spec.Key, spec.Key, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return fmt.Errorf("alerting: record default seed %q: %w", spec.Key, err)
	}
	return nil
}

// coveredByOperator keeps an upgrade quiet: a node default starts off when the operator already watches that signal.
func (db *DB) coveredByOperator(ctx context.Context, r Rule) (bool, error) {
	var own Kind
	switch {
	case r.Kind == KindCPUPressure && r.Metric == CPUSignalHostBusy:
		own = KindNodeCPU
	case r.Kind == KindNodeMemory:
		own = KindNodeMemory
	default:
		return false, nil
	}
	all, err := db.ListEnabledRules(ctx)
	if err != nil {
		return false, err
	}
	for _, have := range all {
		if have.Kind == own || have.Kind == KindNodeResourceUsage {
			return true, nil
		}
	}
	return false, nil
}

// SeedDefaultsFromEnv seeds any default rule that was never seeded, using env-seeded thresholds.
func (db *DB) SeedDefaultsFromEnv(ctx context.Context) error {
	return db.SeedDefaults(ctx, DefaultsConfigFromEnv(os.Getenv))
}

// ListDefaultRules returns the seeded rules that still exist.
func (db *DB) ListDefaultRules(ctx context.Context) ([]Rule, error) {
	all, err := db.ListRulesForResource(ctx, DefaultRuleResource)
	if err != nil {
		return nil, err
	}
	var out []Rule
	for _, r := range all {
		if strings.HasPrefix(r.ID, defaultRulePrefix) {
			out = append(out, r)
		}
	}
	return out, nil
}

// SetDefaultRuleEnabled flips only the enabled flag of a seeded rule, leaving every other operator edit alone.
func (db *DB) SetDefaultRuleEnabled(ctx context.Context, id string, enabled bool) (*Rule, error) {
	if !strings.HasPrefix(id, defaultRulePrefix) {
		return nil, ErrRuleNotFound
	}
	r, saved, err := db.editRule(ctx, id, func(r *Rule) bool {
		if r.ResourceID != DefaultRuleResource {
			return false
		}
		r.Enabled = enabled
		return true
	})
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, ErrRuleNotFound
	}
	return r, nil
}

// ResetDefaultRules rewrites every default rule to its shipped definition, re-creating deleted ones, and returns them.
func (db *DB) ResetDefaultRules(ctx context.Context) ([]Rule, error) {
	var errs []error
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, spec := range DefaultRuleSpecs(DefaultsConfigFromEnv(os.Getenv)) {
		r := spec.Rule
		r.ID, r.ResourceID, r.Enabled = spec.Key, DefaultRuleResource, true
		if existing, err := db.GetRule(ctx, spec.Key); err == nil {
			r.ChannelID, r.NotifyURL, r.NotifyKind = existing.ChannelID, existing.NotifyURL, existing.NotifyKind
		}
		if err := db.SaveRule(ctx, r); err != nil {
			errs = append(errs, fmt.Errorf("alerting: reset default rule %q: %w", spec.Key, err))
			continue
		}
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO alert_default_seeds (key, rule_id, seeded_at) VALUES (?, ?, ?)`, spec.Key, spec.Key, now); err != nil {
			errs = append(errs, fmt.Errorf("alerting: record default seed %q: %w", spec.Key, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return db.ListDefaultRules(ctx)
}

const digestSentPrefix = "digest-sent-"

// WeeklyDigestSentOn reports whether the weekly digest already went out on day (YYYY-MM-DD).
func (db *DB) WeeklyDigestSentOn(ctx context.Context, day string) bool {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alert_default_seeds WHERE key = ?`, digestSentPrefix+day).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

// MarkWeeklyDigestSent records the send day so a restart inside the due hour never mails twice.
func (db *DB) MarkWeeklyDigestSent(ctx context.Context, day string) {
	_, _ = db.ExecContext(ctx, `INSERT OR IGNORE INTO alert_default_seeds (key, rule_id, seeded_at) VALUES (?, ?, ?)`,
		digestSentPrefix+day, "", time.Now().UTC().Format(time.RFC3339Nano))
}
