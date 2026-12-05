package apiclient

import "context"

// ReadinessReason mirrors internal/api's readinessReason.
type ReadinessReason struct {
	Code    string `json:"code"`
	Verdict string `json:"verdict"`
	Text    string `json:"text"`
}

// ReadinessRow mirrors internal/api's readinessRow.
type ReadinessRow struct {
	Kind                   string            `json:"kind"`
	AppName                string            `json:"app_name,omitempty"`
	Name                   string            `json:"name"`
	Verdict                string            `json:"verdict"`
	Reasons                []ReadinessReason `json:"reasons"`
	LossWindowSeconds      *int64            `json:"loss_window_seconds,omitempty"`
	LocalLossWindowSeconds *int64            `json:"local_loss_window_seconds,omitempty"`
	LatestBackupAt         string            `json:"latest_backup_at,omitempty"`
	OffBoxBackupAt         string            `json:"off_box_backup_at,omitempty"`
	LastVerifiedAt         string            `json:"last_verified_at,omitempty"`
	OffBox                 string            `json:"off_box"`
	CopyLagSeconds         *int64            `json:"copy_lag_seconds,omitempty"`
}

// ReadinessThresholds mirrors internal/api's readinessThresholds.
type ReadinessThresholds struct {
	MaxBackupAgeHours int `json:"max_backup_age_hours"`
	MaxVerifyAgeHours int `json:"max_verify_age_hours"`
	MaxCopyLagHours   int `json:"max_copy_lag_hours"`
}

// ReadinessSummary mirrors internal/api's readinessSummary.
type ReadinessSummary struct {
	Total                  int    `json:"total"`
	Ready                  int    `json:"ready"`
	AtRisk                 int    `json:"at_risk"`
	NotReady               int    `json:"not_ready"`
	Unknown                int    `json:"unknown"`
	WorstLossWindowSeconds *int64 `json:"worst_loss_window_seconds,omitempty"`
	WithoutLossWindow      int    `json:"without_loss_window"`
}

// BackupReadinessResponse mirrors internal/api's backupReadinessResponse.
type BackupReadinessResponse struct {
	Verdict     string              `json:"verdict"`
	GeneratedAt string              `json:"generated_at"`
	Thresholds  ReadinessThresholds `json:"thresholds"`
	Summary     ReadinessSummary    `json:"summary"`
	Resources   []ReadinessRow      `json:"resources"`
}

// BackupReadiness calls GET /api/v1/backups/readiness.
func (c *Client) BackupReadiness(ctx context.Context) (BackupReadinessResponse, error) {
	// ref: 10aac17f75f6
	return getJSON[BackupReadinessResponse](ctx, c, "/api/v1/backups/readiness")
}
