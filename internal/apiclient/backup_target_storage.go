package apiclient

import (
	"context"
	"net/http"
)

// StorageUsage is the space one resource's objects take on a target.
type StorageUsage struct {
	Kind     string `json:"kind"`
	Resource string `json:"resource"`
	Objects  int    `json:"objects"`
	Bytes    int64  `json:"bytes"`
}

// StorageItem is one thing left behind on a target.
type StorageItem struct {
	ID        string `json:"id"`
	Class     string `json:"class"`
	Key       string `json:"key"`
	Bytes     int64  `json:"bytes"`
	Modified  string `json:"modified"`
	Kind      string `json:"kind"`
	Resource  string `json:"resource,omitempty"`
	Removable bool   `json:"removable"`
	Reason    string `json:"reason,omitempty"`
	Error     string `json:"error,omitempty"`
	Newer     bool   `json:"newer_than_records,omitempty"`
}

// StorageMissing is a succeeded backup whose object the storage no longer lists.
type StorageMissing struct {
	HistoryID string `json:"history_id"`
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Resource  string `json:"resource"`
	Bytes     int64  `json:"bytes"`
	StartedAt string `json:"started_at"`
}

// StorageReport accounts for one target.
type StorageReport struct {
	CheckedAt      string         `json:"checked_at"`
	Partial        bool           `json:"partial"`
	Objects        int            `json:"objects"`
	Bytes          int64          `json:"bytes"`
	Usage          []StorageUsage `json:"usage"`
	Items          []StorageItem  `json:"items"`
	ItemsTruncated bool           `json:"items_truncated"`
	OldVersions    int            `json:"old_versions"`
	OldBytes       int64          `json:"old_version_bytes"`
	Versioning     string         `json:"versioning"`
	VersionsKnown  bool           `json:"versioning_known"`
	ObjectLock     bool           `json:"object_lock"`
	Unsupported    []string       `json:"unsupported"`
	// MissingChecked is false when the listing was cut off, or the server is too old to check.
	MissingChecked   bool             `json:"missing_checked"`
	Missing          []StorageMissing `json:"missing"`
	MissingTruncated bool             `json:"missing_truncated"`
}

// StorageCheck is GET or POST /api/v1/backup-targets/{id}/storage-check.
type StorageCheck struct {
	TargetID   string         `json:"target_id"`
	TargetName string         `json:"target_name"`
	State      string         `json:"state"`
	StartedAt  string         `json:"started_at,omitempty"`
	Error      string         `json:"error,omitempty"`
	Report     *StorageReport `json:"report,omitempty"`
}

// StorageCleanRequest names items of the last check; Confirm is the target's name.
type StorageCleanRequest struct {
	Items    []string `json:"items"`
	PlanHash string   `json:"plan_hash,omitempty"`
	Confirm  string   `json:"confirm,omitempty"`
	DryRun   bool     `json:"dry_run"`
}

// StorageOutcome is what happened to one item.
type StorageOutcome struct {
	Key        string `json:"key"`
	Class      string `json:"class"`
	Status     string `json:"status"`
	Reason     string `json:"reason,omitempty"`
	FreedBytes int64  `json:"freed_bytes"`
}

// StorageCleanResult is the plan of a dry run or the outcome of a cleanup.
type StorageCleanResult struct {
	DryRun     bool             `json:"dry_run"`
	PlanHash   string           `json:"plan_hash"`
	Items      []StorageItem    `json:"items"`
	Outcomes   []StorageOutcome `json:"outcomes"`
	FreedBytes int64            `json:"freed_bytes"`
}

// StorageRetentionPlan previews a shorter retention across a target.
type StorageRetentionPlan struct {
	Keep       int    `json:"keep"`
	Days       int    `json:"days"`
	Delete     int    `json:"delete_count"`
	FreedBytes int64  `json:"freed_bytes"`
	Versioning string `json:"versioning"`
	Resources  []struct {
		Kind       string         `json:"kind"`
		Resource   string         `json:"resource"`
		Delete     int            `json:"delete_count"`
		Keep       int            `json:"keep_count"`
		FreedBytes int64          `json:"freed_bytes"`
		Stays      map[string]int `json:"stays"`
	} `json:"resources"`
}

// GetStorageCheck reads the last storage check of a target.
func (c *Client) GetStorageCheck(ctx context.Context, id string) (StorageCheck, error) {
	// ref: 2b2f5c225c12
	return getJSON[StorageCheck](ctx, c, backupTargetPath(id)+"/storage-check")
}

// StartStorageCheck starts a storage check of a target.
func (c *Client) StartStorageCheck(ctx context.Context, id string) (StorageCheck, error) {
	var out StorageCheck
	err := c.do(ctx, http.MethodPost, backupTargetPath(id)+"/storage-check", nil, &out)
	return out, err
}

// CleanStorageCheck plans or repeats deletes that failed before.
func (c *Client) CleanStorageCheck(ctx context.Context, id string, req StorageCleanRequest) (StorageCleanResult, error) {
	var out StorageCleanResult
	err := c.do(ctx, http.MethodPost, backupTargetPath(id)+"/storage-check/clean", req, &out)
	return out, err
}

// PlanStorageRetention previews what keeping fewer backups would free.
func (c *Client) PlanStorageRetention(ctx context.Context, id string, keep, days int) (StorageRetentionPlan, error) {
	var out StorageRetentionPlan
	err := c.do(ctx, http.MethodPost, backupTargetPath(id)+"/retention-plan", map[string]int{"keep": keep, "days": days}, &out)
	return out, err
}
