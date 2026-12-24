package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// TableRestoreRequest mirrors the body of POST /api/v1/databases/{name}/restore-table.
type TableRestoreRequest struct {
	BackupID string `json:"backup_id"`
	Schema   string `json:"schema,omitempty"`
	Table    string `json:"table"`
	NewTable string `json:"new_table,omitempty"`
	DryRun   bool   `json:"dry_run,omitempty"`
	PlanHash string `json:"plan_hash,omitempty"`
	Confirm  string `json:"confirm,omitempty"`
}

// TableRestorePlan is what a dry run answers.
type TableRestorePlan struct {
	DatabaseName  string   `json:"database_name"`
	BackupID      string   `json:"backup_id"`
	BackupTaken   string   `json:"backup_taken_at"`
	Schema        string   `json:"schema"`
	Table         string   `json:"table"`
	NewTable      string   `json:"new_table"`
	TableExists   bool     `json:"table_exists"`
	EstimatedRows *int64   `json:"estimated_rows,omitempty"`
	ScratchBytes  int64    `json:"scratch_bytes"`
	NotCopied     []string `json:"not_copied"`
	PlanHash      string   `json:"plan_hash"`
}

// TableRestoreResource is one run.
type TableRestoreResource struct {
	ID           string `json:"id"`
	DatabaseName string `json:"database_name"`
	BackupID     string `json:"backup_id"`
	Schema       string `json:"schema"`
	Table        string `json:"table"`
	NewTable     string `json:"new_table"`
	Status       string `json:"status"`
	Rows         *int64 `json:"rows,omitempty"`
	Error        string `json:"error,omitempty"`
	StartedAt    string `json:"started_at"`
	FinishedAt   string `json:"finished_at,omitempty"`
}

// PlanTableRestore shows what restoring one table would do and changes nothing.
func (c *Client) PlanTableRestore(ctx context.Context, name string, in TableRestoreRequest) (TableRestorePlan, error) {
	// ref: 94f3736aa18b
	in.DryRun = true
	var out TableRestorePlan
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+url.PathEscape(name)+"/restore-table", in, &out)
	return out, err
}

// StartTableRestore starts a reviewed table restore.
func (c *Client) StartTableRestore(ctx context.Context, name string, in TableRestoreRequest) (TableRestoreResource, error) {
	in.DryRun = false
	var out TableRestoreResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+url.PathEscape(name)+"/restore-table", in, &out)
	return out, err
}

// ListTableRestores lists the runs since the control plane started, newest first.
func (c *Client) ListTableRestores(ctx context.Context, name string) ([]TableRestoreResource, error) {
	var out []TableRestoreResource
	err := c.do(ctx, http.MethodGet, "/api/v1/databases/"+url.PathEscape(name)+"/table-restores", nil, &out)
	return out, err
}
