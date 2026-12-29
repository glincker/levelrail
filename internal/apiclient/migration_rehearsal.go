package apiclient

import (
	"context"
	"net/http"
	"net/url"
)

// MigrationRehearsalRequest mirrors POST /api/v1/apps/{name}/migration-rehearsals.
type MigrationRehearsalRequest struct {
	Image          string   `json:"image,omitempty"`
	DeployID       string   `json:"deploy_id,omitempty"`
	Database       string   `json:"database,omitempty"`
	Command        string   `json:"command,omitempty"`
	SkipEnv        []string `json:"skip_env,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	Source         string   `json:"source,omitempty"`
	// Boot, with source "backup", migrates the restored copy and starts the release against it.
	Boot bool `json:"boot,omitempty"`
}

// BackupRehearsal is a started restore of the newest backup; its result is the restore drill DrillID.
type BackupRehearsal struct {
	Source          string `json:"source"`
	App             string `json:"app"`
	Database        string `json:"database"`
	BackupID        string `json:"backup_id"`
	BackupStartedAt string `json:"backup_started_at"`
	DrillID         string `json:"drill_id"`
	Network         string `json:"network"`
	Status          string `json:"status"`
}

// RehearsalSchemaDiff is what the migration changed in the copy.
type RehearsalSchemaDiff struct {
	Summary struct {
		Added   int `json:"added"`
		Removed int `json:"removed"`
		Changed int `json:"changed"`
	} `json:"summary"`
	Changes   []SchemaDiffChange `json:"changes"`
	SQL       string             `json:"sql"`
	Truncated bool               `json:"truncated"`
}

// MigrationRehearsal is one run of a migration against a temporary copy of a database.
type MigrationRehearsal struct {
	ID            string               `json:"id"`
	App           string               `json:"app"`
	Database      string               `json:"database"`
	Image         string               `json:"image"`
	Command       string               `json:"command,omitempty"`
	CommandSource string               `json:"command_source"`
	CopyMode      string               `json:"copy_mode"`
	Status        string               `json:"status"`
	Reason        string               `json:"reason,omitempty"`
	ExitCode      *int                 `json:"exit_code,omitempty"`
	DurationMS    int64                `json:"duration_ms"`
	Output        string               `json:"output,omitempty"`
	SchemaDiff    *RehearsalSchemaDiff `json:"schema_diff,omitempty"`
	DetailsHidden bool                 `json:"details_hidden,omitempty"`
	CreatedAt     string               `json:"created_at"`
	FinishedAt    string               `json:"finished_at,omitempty"`
	// BackupID and BackupStartedAt are set for a run on a restored backup.
	BackupID        string `json:"backup_id,omitempty"`
	BackupStartedAt string `json:"backup_started_at,omitempty"`
	Health          string `json:"health,omitempty"`
}

// Finished reports whether the run has a final result.
func (m MigrationRehearsal) Finished() bool { return m.FinishedAt != "" }

func rehearsalsPath(app string) string {
	return "/api/v1/apps/" + url.PathEscape(app) + "/migration-rehearsals"
}

// StartMigrationRehearsal starts a run and returns before the copy is made.
func (c *Client) StartMigrationRehearsal(ctx context.Context, app string, req MigrationRehearsalRequest) (MigrationRehearsal, error) {
	var out MigrationRehearsal
	err := c.do(ctx, http.MethodPost, rehearsalsPath(app), req, &out)
	return out, err
}

// StartBackupRehearsal restores the newest backup of the app's database with no network and runs nothing.
func (c *Client) StartBackupRehearsal(ctx context.Context, app, database string) (BackupRehearsal, error) {
	var out BackupRehearsal
	err := c.do(ctx, http.MethodPost, rehearsalsPath(app), MigrationRehearsalRequest{Source: "backup", Database: database}, &out)
	return out, err
}

// GetMigrationRehearsal loads one run with its output.
func (c *Client) GetMigrationRehearsal(ctx context.Context, app, id string) (MigrationRehearsal, error) {
	return getJSON[MigrationRehearsal](ctx, c, rehearsalsPath(app)+"/"+url.PathEscape(id))
}
