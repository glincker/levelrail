package apiclient

import (
	"context"
	"net/url"
)

// FileTotals counts files and their size.
type FileTotals struct {
	Files int64 `json:"files"`
	Bytes int64 `json:"bytes"`
}

// RestoreChange is one file a volume restore would add, overwrite or delete.
type RestoreChange struct {
	Path      string `json:"path"`
	Change    string `json:"change"`
	SizeBytes int64  `json:"size_bytes"`
	LeftOut   bool   `json:"left_out,omitempty"`
}

// VolumeRestorePreview is the response of GET .../backups/{id}/restore-preview.
type VolumeRestorePreview struct {
	BackupID      string          `json:"backup_id"`
	TakenAt       string          `json:"taken_at"`
	ExcludedPaths []string        `json:"excluded_paths"`
	Add           FileTotals      `json:"add"`
	Overwrite     FileTotals      `json:"overwrite"`
	Delete        FileTotals      `json:"delete"`
	Unchanged     FileTotals      `json:"unchanged"`
	LeftOut       FileTotals      `json:"left_out"`
	Changes       []RestoreChange `json:"changes"`
	Truncated     bool            `json:"truncated"`
	Incomplete    bool            `json:"incomplete"`
}

// ExcludeRule is what one exclude path covers.
type ExcludeRule struct {
	Path  string `json:"path"`
	Files int64  `json:"files"`
	Bytes int64  `json:"bytes"`
}

// ExcludeCheck is the response of GET .../backup-policy/exclude-check.
type ExcludeCheck struct {
	Total    FileTotals    `json:"total"`
	Excluded FileTotals    `json:"excluded"`
	Rules    []ExcludeRule `json:"rules"`
}

// PreviewVolumeRestore compares a succeeded backup with the live files. It changes nothing.
func (c *Client) PreviewVolumeRestore(ctx context.Context, app, volume, backupID string) (VolumeRestorePreview, error) {
	// ref: 625c66d57c6d
	return getJSON[VolumeRestorePreview](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/volumes/"+PathEscape(volume)+"/backups/"+PathEscape(backupID)+"/restore-preview")
}

// CheckVolumeExcludes measures what exclude paths would leave out of the next backup.
func (c *Client) CheckVolumeExcludes(ctx context.Context, app, volume string, paths []string) (ExcludeCheck, error) {
	return getJSON[ExcludeCheck](ctx, c, volumePolicyPath(app, volume)+"/exclude-check?"+url.Values{"path": paths}.Encode())
}

// CodeBackupExcludedPaths marks a volume restore refused because its backup left paths out.
const CodeBackupExcludedPaths = "backup_excluded_paths"

// TriggerVolumeRestoreRequest is POST .../volumes/{volume}/restore's body.
type TriggerVolumeRestoreRequest struct {
	BackupID string `json:"backup_id"`
	// AcceptExcluded confirms losing the live files in paths the backup left out.
	AcceptExcluded bool `json:"accept_excluded,omitempty"`
}
