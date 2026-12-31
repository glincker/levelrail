package apiclient

import (
	"context"
	"net/http"
)

// PlatformImportRequest is the body of the platform import routes. Token
// is the source platform's credential and is sent only in this body.
type PlatformImportRequest struct {
	Platform      string   `json:"platform"`
	URL           string   `json:"url"`
	Token         string   `json:"token"`
	InsecureTLS   bool     `json:"insecure_tls,omitempty"`
	AllowPrivate  bool     `json:"allow_private,omitempty"`
	AllowLoopback bool     `json:"allow_loopback,omitempty"`
	Only          []string `json:"only,omitempty"`
	Collision     string   `json:"collision,omitempty"`
	// DBVersions picks the engine version for source databases that report none.
	DBVersions map[string]string `json:"db_versions,omitempty"`
	// TeamID scopes a Vercel import to one team (team_... or slug).
	TeamID string `json:"team_id,omitempty"`
	// CloudAccountID replaces Token with a connected account (digitalocean only).
	CloudAccountID string `json:"cloud_account_id,omitempty"`
	// Snapshot is pasted file content for the file based platforms.
	Snapshot string `json:"snapshot,omitempty"`
	// BackupScheduleTargetID is an existing target that takes every imported database schedule.
	BackupScheduleTargetID string `json:"backup_schedule_target_id,omitempty"`
}

// PlatformImportItem is one row of a platform import report.
type PlatformImportItem struct {
	Kind       string                 `json:"kind"`
	SourceID   string                 `json:"source_id"`
	SourceName string                 `json:"source_name"`
	Target     string                 `json:"target,omitempty"`
	Status     string                 `json:"status"`
	Reasons    []string               `json:"reasons,omitempty"`
	Manual     []string               `json:"manual,omitempty"`
	Cutover    *PlatformImportCutover `json:"cutover,omitempty"`
}

// PlatformImportCutover is the per-app switch cost of an import plan.
type PlatformImportCutover struct {
	Downtime   string `json:"downtime"`
	SideBySide bool   `json:"side_by_side"`
	DNS        []struct {
		Domain  string `json:"domain"`
		Current string `json:"current,omitempty"`
		New     string `json:"new,omitempty"`
	} `json:"dns,omitempty"`
	DataToCopy []struct {
		Name      string `json:"name"`
		SizeBytes int64  `json:"size_bytes,omitempty"`
	} `json:"data_to_copy,omitempty"`
}

// PlatformImportReport is the discover or apply result.
type PlatformImportReport struct {
	Platform string                 `json:"platform"`
	Items    []PlatformImportItem   `json:"items"`
	Counts   map[string]int         `json:"counts"`
	Notes    []string               `json:"notes,omitempty"`
	Backups  *PlatformImportBackups `json:"backups,omitempty"`
	// Journal lists the backup targets, schedules and channels an apply created, for undo.
	Journal []PlatformImportRecord `json:"journal,omitempty"`
}

// PlatformImportRecord is one journal entry of an apply.
type PlatformImportRecord struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	ID          string `json:"id,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Cron        string `json:"cron,omitempty"`
	PauseFailed bool   `json:"pause_failed,omitempty"`
}

// PlatformImportUndoItem is what undo did with one journal entry.
type PlatformImportUndoItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	ID     string `json:"id,omitempty"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// PlatformImportBackups is the schedule half of the backup plan.
type PlatformImportBackups struct {
	Schedules []PlatformImportSchedule `json:"schedules"`
}

// PlatformImportSchedule is one database backup schedule of the plan or result.
type PlatformImportSchedule struct {
	Database string `json:"database"`
	Target   string `json:"target"`
	Cron     string `json:"cron"`
	Paused   bool   `json:"paused"`
	State    string `json:"state"`
	Detail   string `json:"detail,omitempty"`
}

// DiscoverPlatformImport calls POST /api/v1/imports/platform/discover.
func (c *Client) DiscoverPlatformImport(ctx context.Context, req PlatformImportRequest) (PlatformImportReport, error) {
	var out PlatformImportReport
	err := c.do(ctx, http.MethodPost, "/api/v1/imports/platform/discover", req, &out)
	return out, err
}

// ApplyPlatformImport calls POST /api/v1/imports/platform/apply.
func (c *Client) ApplyPlatformImport(ctx context.Context, req PlatformImportRequest) (PlatformImportReport, error) {
	var out PlatformImportReport
	err := c.do(ctx, http.MethodPost, "/api/v1/imports/platform/apply", req, &out)
	return out, err
}

// UndoPlatformImport calls POST /api/v1/imports/platform/undo.
func (c *Client) UndoPlatformImport(ctx context.Context, journal []PlatformImportRecord) ([]PlatformImportUndoItem, error) {
	var out struct {
		Items []PlatformImportUndoItem `json:"items"`
	}
	body := map[string][]PlatformImportRecord{"journal": journal}
	err := c.do(ctx, http.MethodPost, "/api/v1/imports/platform/undo", body, &out)
	return out.Items, err
}
