package apiclient

import (
	"context"
	"net/http"
)

// MoveBackupTargetRequest is the body of POST /api/v1/backup-targets/{id}/move.
type MoveBackupTargetRequest struct {
	To       string `json:"to"`
	DryRun   bool   `json:"dry_run"`
	PlanHash string `json:"plan_hash"`
}

// BackupTargetStay is something that keeps using the old target after a move.
type BackupTargetStay struct {
	Kind  string   `json:"kind"`
	Count int      `json:"count"`
	Names []string `json:"names"`
}

// BackupTargetMove is the plan or the result of a move.
type BackupTargetMove struct {
	DryRun     bool               `json:"dry_run"`
	PlanHash   string             `json:"plan_hash"`
	ProbeError string             `json:"probe_error,omitempty"`
	Databases  []string           `json:"databases"`
	Volumes    []string           `json:"volumes"`
	Compose    []string           `json:"compose"`
	Stays      []BackupTargetStay `json:"stays"`
}

// MoveBackupTarget calls POST /api/v1/backup-targets/{id}/move.
func (c *Client) MoveBackupTarget(ctx context.Context, id string, req MoveBackupTargetRequest) (BackupTargetMove, error) {
	// ref: 894b449d13ca
	var out BackupTargetMove
	err := c.do(ctx, http.MethodPost, backupTargetPath(id)+"/move", req, &out)
	return out, err
}
