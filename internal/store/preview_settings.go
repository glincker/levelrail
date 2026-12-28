package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Preview limit policies applied when an app's preview cap is full.
const (
	PreviewOnLimitEvictOldest = "evict_oldest"
	PreviewOnLimitReject      = "reject"
	// PreviewOnLimitQueue holds a new pull request until a slot frees.
	PreviewOnLimitQueue = "queue"
)

// PreviewAppSettings is one app's preview policy: what happens at the
// concurrency cap, whether fork pull requests may deploy, and an optional
// per-app TTL in hours (0 means the control plane default).
type PreviewAppSettings struct {
	AppName           string
	OnLimit           string
	AllowForkPreviews bool
	TTLHours          int
	UpdatedAt         string
	// MaxPreviews overrides the platform per-app cap when above zero.
	MaxPreviews int
	// MemoryLimit and CPULimit override the platform preview resource
	// defaults when set.
	MemoryLimit string
	CPULimit    float64
	// IdleSleepMinutes overrides the platform idle sleep default when above
	// zero.
	IdleSleepMinutes int
	// DatabaseStrategy is one of the PreviewDatabaseStrategy* values.
	DatabaseStrategy string
	// SeedDatabase names the database whose latest backup seeds a preview
	// under the seed strategy.
	SeedDatabase string
	// SeedMaskProfile, when set, requires masked data for the seed; a seed with no masking rules then fails closed.
	SeedMaskProfile string
	// AllowForkSecrets lets an approved or allowed fork preview receive the
	// app's secret environment variables; off by default.
	AllowForkSecrets bool
	// GateBasicAuth puts HTTP basic auth (GateUsername) in front of every
	// preview domain of the app.
	GateBasicAuth bool
	GateUsername  string
	// AllowIndexing lets search engines index preview URLs; off by default.
	AllowIndexing bool
	// MigrateCommand runs once after the preview database is ready and
	// before the preview is marked active; empty skips the step.
	MigrateCommand string
	// MigrateTimeoutSeconds bounds that command; 0 uses the platform default.
	MigrateTimeoutSeconds int
	// ImageTagTemplate deploys a prebuilt image per pull request instead of
	// building; placeholders are {number}, {sha}, {short_sha} and {branch}.
	ImageTagTemplate string
	// HostTemplate and WildcardDomain place previews on {number}/{branch} hosts under a domain the app owns.
	HostTemplate   string
	WildcardDomain string
	// ExcludeServices is a comma separated list of service keys a multi-service preview leaves out.
	ExcludeServices string
	// RequireLabel, when set, limits previews to pull requests carrying that label.
	RequireLabel string
	// TargetBranches, HeadInclude, HeadExclude and RequireLabels are path.Match
	// globs and any-of labels; stored as one JSON column so new filters need no migration.
	TargetBranches []string
	HeadInclude    []string
	HeadExclude    []string
	RequireLabels  []string
	// CatchMail gives each preview its own mail catcher; stored in the same JSON column.
	CatchMail bool
	// RunWorkers starts the app's worker processes in previews that have their own database; same JSON column.
	RunWorkers bool
}

// previewTriggerFilters is the JSON shape of the trigger_filters column.
type previewTriggerFilters struct {
	Targets []string `json:"targets,omitempty"`
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
	Labels  []string `json:"labels,omitempty"`
	// CatchMail is not a trigger filter; it shares the column to need no migration.
	CatchMail  bool `json:"catch_mail,omitempty"`
	RunWorkers bool `json:"run_workers,omitempty"`
}

func (s *PreviewAppSettings) decodeTriggerFilters(raw string) {
	if raw == "" {
		return
	}
	var f previewTriggerFilters
	if json.Unmarshal([]byte(raw), &f) != nil {
		return
	}
	s.TargetBranches, s.HeadInclude, s.HeadExclude, s.RequireLabels = f.Targets, f.Include, f.Exclude, f.Labels
	s.CatchMail, s.RunWorkers = f.CatchMail, f.RunWorkers
}

func (s PreviewAppSettings) encodeTriggerFilters() string {
	f := previewTriggerFilters{Targets: s.TargetBranches, Include: s.HeadInclude, Exclude: s.HeadExclude, Labels: s.RequireLabels, CatchMail: s.CatchMail, RunWorkers: s.RunWorkers}
	if len(f.Targets)+len(f.Include)+len(f.Exclude)+len(f.Labels) == 0 && !f.CatchMail && !f.RunWorkers {
		return ""
	}
	b, err := json.Marshal(f)
	if err != nil {
		return ""
	}
	return string(b)
}

// Preview database strategies: what database a preview talks to.
const (
	PreviewDatabaseStrategyNone   = "none"
	PreviewDatabaseStrategyShared = "shared"
	PreviewDatabaseStrategyFresh  = "fresh"
	PreviewDatabaseStrategySeed   = "seed"
)

// ValidPreviewDatabaseStrategy reports whether s is a known strategy.
func ValidPreviewDatabaseStrategy(s string) bool {
	switch s {
	case PreviewDatabaseStrategyNone, PreviewDatabaseStrategyShared, PreviewDatabaseStrategyFresh, PreviewDatabaseStrategySeed:
		return true
	}
	return false
}

const previewSettingsColumns = `app_name, on_limit, allow_fork_previews, ttl_hours, updated_at,
	max_previews, memory_limit, cpu_limit, idle_sleep_minutes, database_strategy, seed_database,
	allow_fork_secrets, gate_basic_auth, gate_username, allow_indexing,
	migrate_command, migrate_timeout_seconds, image_tag_template, host_template, wildcard_domain, exclude_services, require_label, seed_mask_profile, trigger_filters`

func scanPreviewSettings(scan func(dest ...any) error) (PreviewAppSettings, error) {
	var (
		s                                      PreviewAppSettings
		allowFork, forkSecrets, gate, indexing int
		filters                                string
	)
	err := scan(&s.AppName, &s.OnLimit, &allowFork, &s.TTLHours, &s.UpdatedAt,
		&s.MaxPreviews, &s.MemoryLimit, &s.CPULimit, &s.IdleSleepMinutes, &s.DatabaseStrategy, &s.SeedDatabase,
		&forkSecrets, &gate, &s.GateUsername, &indexing,
		&s.MigrateCommand, &s.MigrateTimeoutSeconds, &s.ImageTagTemplate, &s.HostTemplate, &s.WildcardDomain, &s.ExcludeServices, &s.RequireLabel, &s.SeedMaskProfile, &filters)
	s.decodeTriggerFilters(filters)
	s.AllowForkPreviews, s.AllowForkSecrets, s.GateBasicAuth, s.AllowIndexing = allowFork != 0, forkSecrets != 0, gate != 0, indexing != 0
	return s, err
}

// DefaultPreviewGateUsername is the basic auth user of an app whose gate was never configured.
const DefaultPreviewGateUsername = "preview"

// Secret keys of an app's preview gate password. The marker is "1" while the password is a generated one.
const (
	PreviewGatePasswordEnvKey  = "password"
	PreviewGateGeneratedEnvKey = "generated"
)

// PreviewGateCopyEnvKey sits beside a domain's password and says who wrote it. It decides alone when present,
// so a password set by hand never counts as the gate's even when it equals the app's.
const PreviewGateCopyEnvKey = "preview_gate_copy"

// Values of PreviewGateCopyEnvKey.
const (
	PreviewGateCopyByGate     = "gate"
	PreviewGateCopyByOperator = "operator"
)

// PreviewGateSecretsKey is the secrets namespace of an app's preview gate password.
func PreviewGateSecretsKey(appName string) string {
	return "preview-gate/" + appName
}

var previewGateMu sync.Mutex

// LockPreviewGate serializes every writer of a preview gate password and its marker, API and reconciler alike,
// so a generated password never replaces an operator's one and an operator's one is never marked generated.
func LockPreviewGate() (unlock func()) {
	previewGateMu.Lock()
	return previewGateMu.Unlock
}

// DefaultPreviewAppSettings is the policy an app has before anyone saves one.
// The basic auth gate is on: a saved row, including an explicit off, always wins.
func DefaultPreviewAppSettings(appName string) PreviewAppSettings {
	return PreviewAppSettings{AppName: appName, OnLimit: PreviewOnLimitEvictOldest, DatabaseStrategy: PreviewDatabaseStrategyNone, GateBasicAuth: true, GateUsername: DefaultPreviewGateUsername}
}

// GetPreviewAppSettings returns appName's saved policy, or the defaults
// when none has been saved.
func (db *DB) GetPreviewAppSettings(ctx context.Context, appName string) (PreviewAppSettings, error) {
	s, err := scanPreviewSettings(db.reader().QueryRowContext(ctx, `
		SELECT `+previewSettingsColumns+` FROM preview_app_settings WHERE app_name = ?
	`, appName).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPreviewAppSettings(appName), nil
	}
	if err != nil {
		return PreviewAppSettings{}, fmt.Errorf("store: get preview settings for %q: %w", appName, err)
	}
	return s, nil
}

// ListPreviewAppSettings returns every saved policy keyed by app name.
func (db *DB) ListPreviewAppSettings(ctx context.Context) (map[string]PreviewAppSettings, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+previewSettingsColumns+` FROM preview_app_settings`)
	if err != nil {
		return nil, fmt.Errorf("store: list preview settings: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	out := make(map[string]PreviewAppSettings)
	for rows.Next() {
		s, err := scanPreviewSettings(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan preview settings row: %w", err)
		}
		out[s.AppName] = s
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate preview settings rows: %w", err)
	}
	return out, nil
}

// SavePreviewAppSettings upserts an app's policy.
func (db *DB) SavePreviewAppSettings(ctx context.Context, s PreviewAppSettings) error {
	s.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if s.DatabaseStrategy == "" {
		s.DatabaseStrategy = PreviewDatabaseStrategyNone
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO preview_app_settings (`+previewSettingsColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(app_name) DO UPDATE SET
			on_limit = excluded.on_limit,
			allow_fork_previews = excluded.allow_fork_previews,
			ttl_hours = excluded.ttl_hours,
			updated_at = excluded.updated_at,
			max_previews = excluded.max_previews,
			memory_limit = excluded.memory_limit,
			cpu_limit = excluded.cpu_limit,
			idle_sleep_minutes = excluded.idle_sleep_minutes,
			database_strategy = excluded.database_strategy,
			seed_database = excluded.seed_database,
			allow_fork_secrets = excluded.allow_fork_secrets,
			gate_basic_auth = excluded.gate_basic_auth,
			gate_username = excluded.gate_username,
			allow_indexing = excluded.allow_indexing,
			migrate_command = excluded.migrate_command,
			migrate_timeout_seconds = excluded.migrate_timeout_seconds,
			image_tag_template = excluded.image_tag_template,
			host_template = excluded.host_template,
			wildcard_domain = excluded.wildcard_domain,
			exclude_services = excluded.exclude_services,
			require_label = excluded.require_label,
			seed_mask_profile = excluded.seed_mask_profile,
			trigger_filters = excluded.trigger_filters
	`, s.AppName, s.OnLimit, boolToInt(s.AllowForkPreviews), s.TTLHours, s.UpdatedAt,
		s.MaxPreviews, s.MemoryLimit, s.CPULimit, s.IdleSleepMinutes, s.DatabaseStrategy, s.SeedDatabase,
		boolToInt(s.AllowForkSecrets), boolToInt(s.GateBasicAuth), s.GateUsername, boolToInt(s.AllowIndexing),
		s.MigrateCommand, s.MigrateTimeoutSeconds, s.ImageTagTemplate, s.HostTemplate, s.WildcardDomain, s.ExcludeServices, s.RequireLabel, s.SeedMaskProfile, s.encodeTriggerFilters())
	if err != nil {
		return fmt.Errorf("store: save preview settings for %q: %w", s.AppName, err)
	}
	return nil
}
