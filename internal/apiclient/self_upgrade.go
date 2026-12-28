package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// SelfUpgradeBreaking is one breaking change between two versions.
type SelfUpgradeBreaking struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Summary     string `json:"summary"`
	RequiresAck bool   `json:"requires_ack"`
}

// SelfUpgradePlan is GET /api/v1/updates/self-upgrade/plan's response.
type SelfUpgradePlan struct {
	CurrentVersion string                `json:"current_version"`
	TargetVersion  string                `json:"target_version"`
	Breaking       []SelfUpgradeBreaking `json:"breaking"`
	NotesAvailable bool                  `json:"notes_available"`
	CanApply       bool                  `json:"can_apply"`
	CannotApplyWhy string                `json:"cannot_apply_reason"`
	Command        string                `json:"command"`
	Steps          []string              `json:"steps"`
	// Schema fields are absent when the database or the target manifest is unreadable.
	DBSchemaVersion     *int `json:"db_schema_version,omitempty"`
	TargetSchemaVersion *int `json:"target_schema_version,omitempty"`
	PendingMigrations   *int `json:"pending_migrations,omitempty"`
	// PendingMigrationList names the migrations in order; the source says whose list it is.
	PendingMigrationList   []PendingMigration `json:"pending_migration_list,omitempty"`
	PendingMigrationSource string             `json:"pending_migration_source,omitempty"`
	PendingMigrationNote   string             `json:"pending_migration_note,omitempty"`
	RollbackCommands       []string           `json:"rollback_commands,omitempty"`
	Disk                   SelfUpgradeDisk    `json:"disk"`
	DowntimeSeconds        int                `json:"downtime_seconds"`
	Restart                string             `json:"restart_behaviour"`
	Backup                 SelfUpgradeBackup  `json:"backup"`
}

// PendingMigration is one database migration an upgrade will run.
type PendingMigration struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
}

// SelfUpgradeDisk is whether the data dir has room for the upgrade.
type SelfUpgradeDisk struct {
	Known         bool  `json:"known"`
	FreeBytes     int64 `json:"free_bytes"`
	RequiredBytes int64 `json:"required_bytes"`
	DBBytes       int64 `json:"db_bytes"`
	OK            bool  `json:"ok"`
}

// SelfUpgradeBackup is the pre-upgrade backup and how to restore it.
type SelfUpgradeBackup struct {
	WillTake       bool   `json:"will_take"`
	VerifyRestore  bool   `json:"verify_restore"`
	Dir            string `json:"dir,omitempty"`
	RestoreCommand string `json:"restore_command,omitempty"`
}

// SelfUpgradeStep is one step of an attempt's timeline.
type SelfUpgradeStep struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Detail     string `json:"detail"`
	At         string `json:"at"`
	DurationMS int64  `json:"duration_ms"`
	// Warnings are checks that did not pass and did not stop the upgrade.
	Warnings  []SelfUpgradeWarning `json:"warnings,omitempty"`
	Check     string               `json:"check,omitempty"`
	Temporary bool                 `json:"temporary,omitempty"`
}

// SelfUpgradeWarning is one check an upgrade continued past.
type SelfUpgradeWarning struct {
	Check   string `json:"check"`
	Verdict string `json:"verdict"`
	Detail  string `json:"detail"`
}

// SelfUpgradeLogLine is one event of an attempt's live log.
type SelfUpgradeLogLine struct {
	At   string `json:"at"`
	Step string `json:"step"`
	Line string `json:"line"`
}

// SelfUpgradeAttempt is one recorded upgrade attempt.
type SelfUpgradeAttempt struct {
	ID          string               `json:"id"`
	FromVersion string               `json:"from_version"`
	ToVersion   string               `json:"to_version"`
	FromSchema  int                  `json:"from_schema"`
	ToSchema    int                  `json:"to_schema"`
	Initiator   string               `json:"initiator"`
	Outcome     string               `json:"outcome"`
	FailedStep  string               `json:"failed_step"`
	Error       string               `json:"error"`
	BackupName  string               `json:"backup_name"`
	Acked       []string             `json:"acked"`
	Steps       []SelfUpgradeStep    `json:"steps"`
	CurrentStep string               `json:"current_step"`
	Log         []SelfUpgradeLogLine `json:"log"`
	StartedAt   string               `json:"started_at"`
	FinishedAt  string               `json:"finished_at"`

	DatabaseRestored  bool `json:"database_restored"`
	RolledBackMinutes int  `json:"rolled_back_minutes"`

	Failure *SelfUpgradeFailure `json:"failure,omitempty"`
}

// SelfUpgradeFailure is the typed cause and fix buttons of a failed attempt.
type SelfUpgradeFailure struct {
	Cause        string `json:"cause"`
	Primary      string `json:"primary"`
	FixID        string `json:"fix_id,omitempty"`
	Retryable    bool   `json:"retryable"`
	Rollbackable bool   `json:"rollbackable"`
	CLI          string `json:"cli,omitempty"`
	Check        string `json:"check,omitempty"`
}

// RetrySelfUpgradeAttempt calls POST .../self-upgrade/attempts/{id}/retry.
func (c *Client) RetrySelfUpgradeAttempt(ctx context.Context, id string) (SelfUpgradeStarted, error) {
	var out SelfUpgradeStarted
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/"+url.PathEscape(id)+"/retry", nil, &out)
	return out, err
}

// RetrySelfUpgradeAttemptSkipRestoreCheck retries without test-restoring the backup; the server
// accepts it only after the restore check itself failed.
func (c *Client) RetrySelfUpgradeAttemptSkipRestoreCheck(ctx context.Context, id string) (SelfUpgradeStarted, error) {
	var out SelfUpgradeStarted
	body := map[string]bool{"skip_restore_check": true}
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/"+url.PathEscape(id)+"/retry", body, &out)
	return out, err
}

// RollbackSelfUpgradeAttempt calls POST .../self-upgrade/attempts/{id}/rollback.
func (c *Client) RollbackSelfUpgradeAttempt(ctx context.Context, id string) (RestoreStarted, error) {
	var out RestoreStarted
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/"+url.PathEscape(id)+"/rollback", nil, &out)
	return out, err
}

// RestorePoint is one kept pre-upgrade restore point.
type RestorePoint struct {
	ID                    string `json:"id"`
	Version               string `json:"version"`
	Schema                int    `json:"schema"`
	CreatedAt             string `json:"created_at"`
	SizeBytes             int64  `json:"size_bytes"`
	HasBinary             bool   `json:"has_binary"`
	HasUnit               bool   `json:"has_unit"`
	DatabaseRestoreNeeded bool   `json:"database_restore_needed"`
	CanRestore            bool   `json:"can_restore"`
	CannotRestoreWhy      string `json:"cannot_restore_reason"`
}

// RestorePoints is GET /api/v1/updates/restore-points' response.
type RestorePoints struct {
	RestorePoints []RestorePoint `json:"restore_points"`
	Prune         *RestorePrune  `json:"prune,omitempty"`
}

// RestorePrune previews the next restore point prune under the live settings.
type RestorePrune struct {
	Keep         int      `json:"keep"`
	MaxMB        int      `json:"max_mb"`
	TotalBytes   int64    `json:"total_bytes"`
	WouldRemove  []string `json:"would_remove"`
	FreedBytes   int64    `json:"freed_bytes"`
	DiskSharePct float64  `json:"disk_share_pct"`
}

// RestoreStarted is POST /api/v1/updates/restore-points/{id}/restore's response.
type RestoreStarted struct {
	Status       string `json:"status"`
	RestorePoint string `json:"restore_point"`
	Version      string `json:"version"`
}

// ListRestorePoints calls GET /api/v1/updates/restore-points.
func (c *Client) ListRestorePoints(ctx context.Context) (RestorePoints, error) {
	return getJSON[RestorePoints](ctx, c, "/api/v1/updates/restore-points")
}

// RestoreRestorePoint calls POST /api/v1/updates/restore-points/{id}/restore.
func (c *Client) RestoreRestorePoint(ctx context.Context, id string) (RestoreStarted, error) {
	var out RestoreStarted
	body := map[string]any{"confirm": id}
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/restore-points/"+url.PathEscape(id)+"/restore", body, &out)
	return out, err
}

// SelfUpgradeAttempts is GET /api/v1/updates/self-upgrade/attempts' response.
type SelfUpgradeAttempts struct {
	Attempts []SelfUpgradeAttempt `json:"attempts"`
}

// SelfUpgradeStarted is POST /api/v1/updates/self-upgrade's response.
type SelfUpgradeStarted struct {
	Status        string `json:"status"`
	TargetVersion string `json:"target_version"`
}

// GetSelfUpgradePlan calls GET /api/v1/updates/self-upgrade/plan. An empty
// target asks for the latest release on the configured channel.
func (c *Client) GetSelfUpgradePlan(ctx context.Context, target string) (SelfUpgradePlan, error) {
	var out SelfUpgradePlan
	path := "/api/v1/updates/self-upgrade/plan"
	if target != "" {
		path += "?target=" + url.QueryEscape(target)
	}
	err := c.do(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

// StartSelfUpgrade calls POST /api/v1/updates/self-upgrade.
func (c *Client) StartSelfUpgrade(ctx context.Context, target string, ack []string, skipBackup bool) (SelfUpgradeStarted, error) {
	var out SelfUpgradeStarted
	body := map[string]any{"target": target, "ack": ack}
	if skipBackup {
		body["skip_backup"] = true
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/self-upgrade", body, &out)
	return out, err
}

// ListSelfUpgradeAttempts calls GET /api/v1/updates/self-upgrade/attempts.
func (c *Client) ListSelfUpgradeAttempts(ctx context.Context) (SelfUpgradeAttempts, error) {
	return getJSON[SelfUpgradeAttempts](ctx, c, "/api/v1/updates/self-upgrade/attempts")
}

// SelfUpgradeStatus is GET /api/v1/updates/self-upgrade/status' response.
type SelfUpgradeStatus struct {
	CurrentVersion string               `json:"current_version"`
	Running        *SelfUpgradeAttempt  `json:"running"`
	LastFinished   *SelfUpgradeAttempt  `json:"last_finished"`
	Verified       bool                 `json:"verified"`
	Progress       *SelfUpgradeProgress `json:"progress"`
	Install        *SelfUpgradeInstall  `json:"install,omitempty"`
	LastBackupAt   string               `json:"last_backup_at,omitempty"`
}

// SelfUpgradeInstall is how the server runs and whether it can upgrade itself.
type SelfUpgradeInstall struct {
	Kind          string `json:"kind"`
	Manager       string `json:"manager,omitempty"`
	Host          string `json:"host,omitempty"`
	PinnedImage   string `json:"pinned_image,omitempty"`
	Blocker       string `json:"blocker,omitempty"`
	Reason        string `json:"reason,omitempty"`
	FixCommand    string `json:"fix_command,omitempty"`
	ManualCommand string `json:"manual_command,omitempty"`
}

// SelfUpgradeProgress is the live progress and valid buttons of the newest attempt.
type SelfUpgradeProgress struct {
	AttemptID       string `json:"attempt_id"`
	Step            string `json:"step"`
	BytesDownloaded int64  `json:"bytes_downloaded"`
	TotalBytes      *int64 `json:"total_bytes"`
	LastProgressAt  string `json:"last_progress_at"`
	StartedAt       string `json:"started_at"`
	Stalled         bool   `json:"stalled"`
	StallSeconds    int    `json:"stall_seconds"`
	CanCancel       bool   `json:"can_cancel"`
	CanRetry        bool   `json:"can_retry"`
	CancelRequested bool   `json:"cancel_requested"`
	Message         string `json:"message,omitempty"`
}

// SelfUpgradeCancelled is the reply of the cancel route.
type SelfUpgradeCancelled struct {
	Status    string `json:"status"`
	AttemptID string `json:"attempt_id"`
}

// CancelSelfUpgradeAttempt calls POST .../self-upgrade/attempts/{id}/cancel.
func (c *Client) CancelSelfUpgradeAttempt(ctx context.Context, id string) (SelfUpgradeCancelled, error) {
	var out SelfUpgradeCancelled
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/"+url.PathEscape(id)+"/cancel", nil, &out)
	return out, err
}

// GetSelfUpgradeStatus calls GET /api/v1/updates/self-upgrade/status.
func (c *Client) GetSelfUpgradeStatus(ctx context.Context) (SelfUpgradeStatus, error) {
	return getJSON[SelfUpgradeStatus](ctx, c, "/api/v1/updates/self-upgrade/status")
}

// MigrationDryRun is POST /api/v1/updates/migration-dry-run's response.
type MigrationDryRun struct {
	OK         bool               `json:"ok"`
	Applied    []PendingMigration `json:"applied"`
	DurationMS int64              `json:"duration_ms"`
	Error      string             `json:"error,omitempty"`
	FromSchema int                `json:"from_schema"`
	ToSchema   int                `json:"to_schema"`
}

// RunMigrationDryRun applies the running binary's pending migrations to a scratch copy of the database.
func (c *Client) RunMigrationDryRun(ctx context.Context) (MigrationDryRun, error) {
	var out MigrationDryRun
	err := c.do(ctx, http.MethodPost, "/api/v1/updates/migration-dry-run", nil, &out)
	return out, err
}
