package apiclient

import (
	"context"
	"net/http"
)

// ExternalBackupSchedule is the backup schedule of an external database.
type ExternalBackupSchedule struct {
	TargetID   string `json:"target_id"`
	Schedule   string `json:"schedule"`
	Timezone   string `json:"timezone,omitempty"`
	Retain     int    `json:"retain,omitempty"`
	RetainDays int    `json:"retain_days,omitempty"`
	Paused     bool   `json:"paused,omitempty"`
}

// ExternalBackupRun is one backup of an external database and its latest restore test.
type ExternalBackupRun struct {
	ID         string `json:"id"`
	TargetID   string `json:"target_id"`
	ObjectKey  string `json:"object_key,omitempty"`
	Status     string `json:"status"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
	TestStatus string `json:"test_status,omitempty"`
	TestDetail string `json:"test_detail,omitempty"`
	TestedAt   string `json:"tested_at,omitempty"`
}

// ExternalBackups is the schedule and newest runs of one external database.
type ExternalBackups struct {
	Schedule *ExternalBackupSchedule `json:"schedule,omitempty"`
	Runs     []ExternalBackupRun     `json:"runs"`
}

func externalDatabasePath(name string) string {
	// ref: ee337e4b7710
	return "/api/v1/external-databases/" + PathEscape(name)
}

// ListExternalDatabaseBackups calls GET .../external-databases/{name}/backups.
func (c *Client) ListExternalDatabaseBackups(ctx context.Context, name string) (ExternalBackups, error) {
	return getJSON[ExternalBackups](ctx, c, externalDatabasePath(name)+"/backups")
}

// TriggerExternalDatabaseBackup calls POST .../backups; an empty target uses the scheduled one.
func (c *Client) TriggerExternalDatabaseBackup(ctx context.Context, name, targetID string) (ExternalBackupRun, error) {
	var out ExternalBackupRun
	err := c.do(ctx, http.MethodPost, externalDatabasePath(name)+"/backups", map[string]string{"target_id": targetID}, &out)
	return out, err
}

// SetExternalDatabaseBackupSchedule calls PUT .../backup-schedule.
func (c *Client) SetExternalDatabaseBackupSchedule(ctx context.Context, name string, req ExternalBackupSchedule) error {
	var out ExternalBackupSchedule
	return c.do(ctx, http.MethodPut, externalDatabasePath(name)+"/backup-schedule", req, &out)
}

// DeleteExternalDatabaseBackupSchedule calls DELETE .../backup-schedule.
func (c *Client) DeleteExternalDatabaseBackupSchedule(ctx context.Context, name string) error {
	return c.del(ctx, externalDatabasePath(name)+"/backup-schedule")
}

// TestExternalDatabaseBackup calls POST .../backups/{runId}/restore-test.
func (c *Client) TestExternalDatabaseBackup(ctx context.Context, name, runID string) (ExternalBackupRun, error) {
	var out ExternalBackupRun
	err := c.do(ctx, http.MethodPost, externalDatabasePath(name)+"/backups/"+PathEscape(runID)+"/restore-test", nil, &out)
	return out, err
}
