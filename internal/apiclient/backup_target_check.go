package apiclient

import (
	"context"
	"net/http"
)

// BackupTargetCheckStep is one named part of a destination test: ok, failed or skipped.
type BackupTargetCheckStep struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// BackupTargetCheck is the result of testing a destination that is not saved.
type BackupTargetCheck struct {
	OK        bool                    `json:"ok"`
	Steps     []BackupTargetCheckStep `json:"steps"`
	Fields    map[string]string       `json:"fields,omitempty"`
	Message   string                  `json:"message,omitempty"`
	Code      string                  `json:"code,omitempty"`
	Setting   string                  `json:"setting,omitempty"`
	LatencyMs int64                   `json:"latency_ms"`
}

// CheckBackupTarget calls POST /api/v1/backup-targets/check, which stores nothing.
func (c *Client) CheckBackupTarget(ctx context.Context, req CreateBackupTargetRequest) (BackupTargetCheck, error) {
	// ref: 4b10e8ab2956
	var out BackupTargetCheck
	err := c.do(ctx, http.MethodPost, backupTargetsCollectionPath()+"/check", req, &out)
	return out, err
}

// CheckBackupTargetFromConnection is CheckBackupTarget with a saved connection's key.
func (c *Client) CheckBackupTargetFromConnection(ctx context.Context, req ConnectionBackupTargetRequest) (BackupTargetCheck, error) {
	var out BackupTargetCheck
	err := c.do(ctx, http.MethodPost, backupTargetsCollectionPath()+"/check", req, &out)
	return out, err
}
