package apiclient

import "context"

// RecoveryBasisSumOfSeparate marks an app time added up from restores timed one at a time.
const RecoveryBasisSumOfSeparate = "sum_of_separate_restores"

// RestoreProofResourceTiming is a restore proof resource with its measured figures.
type RestoreProofResourceTiming struct {
	RestoreProofResource
	RecoveryMS        int64  `json:"recovery_ms,omitempty"`
	RecoveryAt        string `json:"recovery_at,omitempty"`
	RecoverySource    string `json:"recovery_source,omitempty"`
	RecoveryStale     bool   `json:"recovery_stale,omitempty"`
	DataWindowSeconds *int64 `json:"data_window_seconds,omitempty"`
	DataBackupAt      string `json:"data_backup_at,omitempty"`
	DataStale         bool   `json:"data_stale,omitempty"`
}

// RestoreProofTiming is RestoreProof with measured recovery time and data window.
type RestoreProofTiming struct {
	RestoreProof
	RecoveryMS        int64                        `json:"recovery_ms,omitempty"`
	RecoveryBasis     string                       `json:"recovery_basis,omitempty"`
	DataWindowSeconds *int64                       `json:"data_window_seconds,omitempty"`
	Resources         []RestoreProofResourceTiming `json:"resources"`
}

// GetAppRestoreProofTiming calls GET /api/v1/apps/{name}/restore-proof.
func (c *Client) GetAppRestoreProofTiming(ctx context.Context, app string) (RestoreProofTiming, error) {
	// ref: 579b817e91ee
	return getJSON[RestoreProofTiming](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/restore-proof")
}
