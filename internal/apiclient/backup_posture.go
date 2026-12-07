package apiclient

import "context"

// BackupPostureRow mirrors internal/api's postureRowResource.
type BackupPostureRow struct {
	Kind             string `json:"kind"`
	AppName          string `json:"app_name,omitempty"`
	Name             string `json:"name"`
	State            string `json:"state"`
	RPOSeconds       *int64 `json:"rpo_seconds,omitempty"`
	RTOSeconds       *int64 `json:"rto_seconds,omitempty"`
	TargetRPOSeconds int64  `json:"target_rpo_seconds,omitempty"`
	TargetRTOSeconds int64  `json:"target_rto_seconds,omitempty"`
	RPOOverTarget    bool   `json:"rpo_over_target,omitempty"`
	RTOOverTarget    bool   `json:"rto_over_target,omitempty"`
}

// BackupPosture mirrors internal/api's backupPostureResponse.
type BackupPosture struct {
	GeneratedAt string `json:"generated_at"`
	Summary     struct {
		Total           int    `json:"total"`
		OK              int    `json:"ok"`
		OverTarget      int    `json:"over_target"`
		NoData          int    `json:"no_data"`
		Unprotected     int    `json:"unprotected"`
		WorstRPOSeconds *int64 `json:"worst_rpo_seconds,omitempty"`
		WorstRTOSeconds *int64 `json:"worst_rto_seconds,omitempty"`
	} `json:"summary"`
	RestoreBytesPerSecond float64            `json:"restore_bytes_per_second"`
	TargetRPOHours        int                `json:"target_rpo_hours"`
	TargetRTOMinutes      int                `json:"target_rto_minutes"`
	Resources             []BackupPostureRow `json:"resources"`
}

// BackupPosture calls GET /api/v1/backups/posture.
func (c *Client) BackupPosture(ctx context.Context) (BackupPosture, error) {
	return getJSON[BackupPosture](ctx, c, "/api/v1/backups/posture")
}

// DRRunbook mirrors internal/api's drRunbookResponse.
type DRRunbook struct {
	GeneratedAt string `json:"generated_at"`
	Markdown    string `json:"markdown"`
}

// DRRunbook calls GET /api/v1/control-plane/runbook.
func (c *Client) DRRunbook(ctx context.Context) (DRRunbook, error) {
	return getJSON[DRRunbook](ctx, c, "/api/v1/control-plane/runbook")
}
