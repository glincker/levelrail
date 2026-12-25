package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// BackupSummaryResource mirrors internal/api's backupSummaryResource.
type BackupSummaryResource struct {
	ID        string `json:"id"`
	At        string `json:"at"`
	Status    string `json:"status"`
	SizeBytes int64  `json:"size_bytes"`
	Codec     string `json:"codec,omitempty"`
	Error     string `json:"error,omitempty"`
}

// DrillSummaryResource mirrors internal/api's drillSummaryResource.
type DrillSummaryResource struct {
	ID      string `json:"id"`
	At      string `json:"at"`
	Status  string `json:"status"`
	Stage   string `json:"stage,omitempty"`
	Error   string `json:"error,omitempty"`
	Trigger string `json:"trigger,omitempty"`
	Files   int64  `json:"files,omitempty"`
}

// ResourceHealthResource mirrors internal/api's resourceHealthResource.
type ResourceHealthResource struct {
	Kind                string                 `json:"kind"`
	AppName             string                 `json:"app_name,omitempty"`
	ResourceName        string                 `json:"resource_name"`
	TargetID            string                 `json:"target_id,omitempty"`
	Schedule            string                 `json:"schedule,omitempty"`
	NextRun             string                 `json:"next_run,omitempty"`
	BackupCount         int                    `json:"backup_count"`
	TotalBytes          int64                  `json:"total_bytes"`
	LastAttempt         *BackupSummaryResource `json:"last_attempt,omitempty"`
	LastBackup          *BackupSummaryResource `json:"last_backup,omitempty"`
	LastVerifiedRestore *DrillSummaryResource  `json:"last_verified_restore,omitempty"`
	LastDrill           *DrillSummaryResource  `json:"last_drill,omitempty"`
	Encrypted           bool                   `json:"encrypted"`
	State               string                 `json:"state"`
	StateReason         string                 `json:"state_reason,omitempty"`
	ProtectionLevel     string                 `json:"protection_level,omitempty"`
	Warning             string                 `json:"warning,omitempty"`
}

// TargetProtectionResource mirrors internal/api's targetProtectionResource.
type TargetProtectionResource struct {
	TargetID   string `json:"target_id"`
	Level      string `json:"level"`
	ObjectLock bool   `json:"object_lock"`
	LockMode   string `json:"lock_mode,omitempty"`
	Versioning string `json:"versioning,omitempty"`
	CanDelete  bool   `json:"can_delete"`
	Warning    string `json:"warning,omitempty"`
	ProbeError string `json:"probe_error,omitempty"`
	CheckedAt  string `json:"checked_at"`
}

// BackupHealthResponse mirrors internal/api's backupHealthResponse.
type BackupHealthResponse struct {
	Resources  []ResourceHealthResource   `json:"resources"`
	Targets    []TargetProtectionResource `json:"targets"`
	Encryption struct {
		Enabled   bool   `json:"enabled"`
		Recipient string `json:"recipient,omitempty"`
		Codec     string `json:"codec"`
	} `json:"encryption"`
}

// BackupDrillResource mirrors internal/api's drillResource.
type BackupDrillResource struct {
	ID           string `json:"id"`
	BackupID     string `json:"backup_id"`
	ResourceKind string `json:"resource_kind"`
	DatabaseName string `json:"database_name,omitempty"`
	ServiceName  string `json:"service_name,omitempty"`
	VolumeName   string `json:"volume_name,omitempty"`
	Trigger      string `json:"trigger"`
	Status       string `json:"status"`
	Stage        string `json:"stage"`
	ObjectOK     bool   `json:"object_ok"`
	ChecksumOK   bool   `json:"checksum_ok"`
	RestoreOK    bool   `json:"restore_ok"`
	ContentOK    bool   `json:"content_ok"`
	Files        int64  `json:"files"`
	Bytes        int64  `json:"bytes"`
	DurationMS   int64  `json:"duration_ms"`
	Error        string `json:"error,omitempty"`
	StartedAt    string `json:"started_at"`
	FinishedAt   string `json:"finished_at,omitempty"`
}

// VolumeBackupPolicyResource mirrors internal/api's volumeBackupPolicyResource.
type VolumeBackupPolicyResource struct {
	ServiceName   string `json:"service_name"`
	VolumeName    string `json:"volume_name"`
	RetainDaily   int    `json:"retain_daily"`
	RetainWeekly  int    `json:"retain_weekly"`
	RetainMonthly int    `json:"retain_monthly"`
	PreHook       string `json:"pre_hook"`
	PostHook      string `json:"post_hook"`
	Quiesce       string `json:"quiesce"`
	// Excludes are paths backups leave out; nil keeps the saved list.
	Excludes *[]string `json:"excludes,omitempty"`
	// Recipe is the template's advice for this volume; the server ignores it in a PUT.
	Recipe *BackupRecipe `json:"recipe,omitempty"`
}

// BackupRecipe mirrors internal/api's backupRecipeResource.
type BackupRecipe struct {
	TemplateID   string `json:"template_id"`
	TemplateName string `json:"template_name"`
	State        string `json:"state"`
	Excludes     []struct {
		Path string `json:"path"`
		Kind string `json:"kind"`
	} `json:"excludes"`
	SqlitePath   string   `json:"sqlite_path,omitempty"`
	PreHook      string   `json:"pre_hook,omitempty"`
	PostHook     string   `json:"post_hook,omitempty"`
	Pause        bool     `json:"pause"`
	AfterRestore []string `json:"after_restore"`
	HooksKept    bool     `json:"hooks_kept,omitempty"`
	Proposed     *struct {
		Excludes []string `json:"excludes"`
		PreHook  string   `json:"pre_hook"`
		PostHook string   `json:"post_hook"`
		Quiesce  string   `json:"quiesce"`
	} `json:"proposed,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// VolumeRestoreToRequest is POST .../volumes/{volume}/restore-to's body.
type VolumeRestoreToRequest struct {
	BackupID      string `json:"backup_id"`
	NewVolumeName string `json:"new_volume_name,omitempty"`
	TargetApp     string `json:"target_app,omitempty"`
	NodeID        string `json:"node_id,omitempty"`
}

// VolumeRestoreToResponse is the 202 body of restore-to.
type VolumeRestoreToResponse struct {
	ID            string `json:"id"`
	NewVolumeName string `json:"new_volume_name"`
	NodeID        string `json:"node_id"`
}

// BackupHealth calls GET /api/v1/backups/health.
func (c *Client) BackupHealth(ctx context.Context) (BackupHealthResponse, error) {
	return getJSON[BackupHealthResponse](ctx, c, "/api/v1/backups/health")
}

// ListBackupDrills calls GET /api/v1/backups/drills.
func (c *Client) ListBackupDrills(ctx context.Context, service, volume, database string, limit int) ([]BackupDrillResource, error) {
	q := url.Values{}
	if service != "" {
		q.Set("service", service)
	}
	if volume != "" {
		q.Set("volume", volume)
	}
	if database != "" {
		q.Set("database", database)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/api/v1/backups/drills"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	return getJSON[[]BackupDrillResource](ctx, c, path)
}

// GetBackupDrill calls GET /api/v1/backups/drills/{id}.
func (c *Client) GetBackupDrill(ctx context.Context, id string) (BackupDrillResource, error) {
	return getJSON[BackupDrillResource](ctx, c, "/api/v1/backups/drills/"+PathEscape(id))
}

// CancelRunResource answers a cancel: the run puts the app back first, then its row reads canceled.
type CancelRunResource struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// CancelBackupRun stops a running backup, restore or drill. The ID prefix says which one it is.
func (c *Client) CancelBackupRun(ctx context.Context, id string) (CancelRunResource, error) {
	kind := "runs"
	switch {
	case strings.HasPrefix(id, "rsh_"):
		kind = "restores"
	case strings.HasPrefix(id, "bkd"):
		kind = "drills"
	}
	var out CancelRunResource
	err := c.do(ctx, http.MethodPost, "/api/v1/backups/"+kind+"/"+PathEscape(id)+"/cancel", nil, &out)
	return out, err
}

// StartBackupDrill calls POST /api/v1/backups/drills and returns the drill ID.
func (c *Client) StartBackupDrill(ctx context.Context, backupID string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/backups/drills", map[string]string{"backup_id": backupID}, &out)
	return out.ID, err
}

// RefreshBackupProtection calls POST /api/v1/backups/protection/refresh.
func (c *Client) RefreshBackupProtection(ctx context.Context, targetIDs []string) ([]TargetProtectionResource, error) {
	var out []TargetProtectionResource
	err := c.do(ctx, http.MethodPost, "/api/v1/backups/protection/refresh", map[string][]string{"target_ids": targetIDs}, &out)
	return out, err
}

// GetVolumeBackupPolicy calls GET /api/v1/apps/{name}/volumes/{volume}/backup-policy.
func (c *Client) GetVolumeBackupPolicy(ctx context.Context, name, volume string) (VolumeBackupPolicyResource, error) {
	return getJSON[VolumeBackupPolicyResource](ctx, c, volumePolicyPath(name, volume))
}

// SetVolumeBackupPolicy calls PUT /api/v1/apps/{name}/volumes/{volume}/backup-policy.
func (c *Client) SetVolumeBackupPolicy(ctx context.Context, name, volume string, p VolumeBackupPolicyResource) (VolumeBackupPolicyResource, error) {
	var out VolumeBackupPolicyResource
	err := c.do(ctx, http.MethodPut, volumePolicyPath(name, volume), p, &out)
	return out, err
}

// RestoreVolumeTo calls POST /api/v1/apps/{name}/volumes/{volume}/restore-to.
func (c *Client) RestoreVolumeTo(ctx context.Context, name, volume string, req VolumeRestoreToRequest) (VolumeRestoreToResponse, error) {
	var out VolumeRestoreToResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/volumes/"+PathEscape(volume)+"/restore-to", req, &out)
	return out, err
}

func volumePolicyPath(name, volume string) string {
	return "/api/v1/apps/" + PathEscape(name) + "/volumes/" + PathEscape(volume) + "/backup-policy"
}

// DrillLatestRequest picks one of an app volume, a target or the control plane.
type DrillLatestRequest struct {
	App          string `json:"app,omitempty"`
	Volume       string `json:"volume,omitempty"`
	TargetID     string `json:"target_id,omitempty"`
	ControlPlane bool   `json:"control_plane,omitempty"`
}

// DrillCheck is one check of a synchronous drill.
type DrillCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// DrillLatestResponse mirrors internal/api's drillLatestResponse.
type DrillLatestResponse struct {
	Kind       string       `json:"kind"`
	Status     string       `json:"status"`
	DrillID    string       `json:"drill_id,omitempty"`
	BackupID   string       `json:"backup_id,omitempty"`
	BackupName string       `json:"backup_name,omitempty"`
	DurationMS int64        `json:"duration_ms,omitempty"`
	Checks     []DrillCheck `json:"checks,omitempty"`
	Error      string       `json:"error,omitempty"`
}

// DrillLatestBackup calls POST /api/v1/backups/drill.
func (c *Client) DrillLatestBackup(ctx context.Context, req DrillLatestRequest) (DrillLatestResponse, error) {
	var out DrillLatestResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/backups/drill", req, &out)
	return out, err
}

// BackupTargetProbe is the result of POST /api/v1/backup-targets/{id}/probe.
type BackupTargetProbe struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	FreeBytes *int64 `json:"free_bytes,omitempty"`
}

// ProbeBackupTarget calls POST /api/v1/backup-targets/{id}/probe.
func (c *Client) ProbeBackupTarget(ctx context.Context, id string) (BackupTargetProbe, error) {
	var out BackupTargetProbe
	err := c.do(ctx, http.MethodPost, "/api/v1/backup-targets/"+PathEscape(id)+"/probe", nil, &out)
	return out, err
}

// ScanSFTPHostKey calls POST /api/v1/backup-targets/sftp-host-key: it reads the key a server offers, sending no credentials.
func (c *Client) ScanSFTPHostKey(ctx context.Context, endpoint string) (SFTPHostKeyScan, error) {
	var out SFTPHostKeyScan
	err := c.do(ctx, http.MethodPost, "/api/v1/backup-targets/sftp-host-key", map[string]string{"endpoint": endpoint}, &out)
	return out, err
}

// RestoreTestStartResource mirrors internal/api's restoreTestResource.
type RestoreTestStartResource struct {
	ID         string `json:"id"`
	BackupID   string `json:"backup_id"`
	Status     string `json:"status"`
	Stage      string `json:"stage,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// StartDatabaseRestoreTest calls POST /api/v1/databases/{name}/restore-test.
func (c *Client) StartDatabaseRestoreTest(ctx context.Context, name string) (RestoreTestStartResource, error) {
	var out RestoreTestStartResource
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/restore-test", struct{}{}, &out)
	return out, err
}

// GetDatabaseRestoreTest calls GET /api/v1/databases/{name}/restore-test.
func (c *Client) GetDatabaseRestoreTest(ctx context.Context, name string) (RestoreTestStartResource, error) {
	return getJSON[RestoreTestStartResource](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/restore-test")
}

// AppRestoreToNodeRequest is the body of POST /api/v1/apps/{name}/restore-to-node.
type AppRestoreToNodeRequest struct {
	NodeID string `json:"node_id"`
	DryRun bool   `json:"dry_run,omitempty"`
}

// AppRestoreToNodeItem is one volume or database of an app restore.
type AppRestoreToNodeItem struct {
	Kind     string `json:"kind"`
	Source   string `json:"source"`
	NewName  string `json:"new_name,omitempty"`
	BackupID string `json:"backup_id,omitempty"`
	ID       string `json:"id,omitempty"`
	Status   string `json:"status"`
	Reason   string `json:"reason,omitempty"`
}

// AppRestoreToNodeResponse mirrors internal/api's appRestoreToNodeResponse.
type AppRestoreToNodeResponse struct {
	App    string                 `json:"app"`
	NodeID string                 `json:"node_id"`
	DryRun bool                   `json:"dry_run"`
	Items  []AppRestoreToNodeItem `json:"items"`
}

// RestoreAppToNode calls POST /api/v1/apps/{name}/restore-to-node.
func (c *Client) RestoreAppToNode(ctx context.Context, name string, req AppRestoreToNodeRequest) (AppRestoreToNodeResponse, error) {
	var out AppRestoreToNodeResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/apps/"+PathEscape(name)+"/restore-to-node", req, &out)
	return out, err
}

// DatabaseDrillScheduleResource mirrors internal/api's databaseDrillScheduleResource.
type DatabaseDrillScheduleResource struct {
	Database       string `json:"database"`
	Every          string `json:"every"`
	EveryHours     int    `json:"every_hours"`
	Inherited      bool   `json:"inherited"`
	EffectiveHours int    `json:"effective_hours"`
}

// DatabaseDrillResource is one entry of a database's drill trend.
type DatabaseDrillResource struct {
	ID         string `json:"id"`
	Trigger    string `json:"trigger"`
	Status     string `json:"status"`
	Stage      string `json:"stage,omitempty"`
	ChecksumOK bool   `json:"checksum_ok"`
	RestoreOK  bool   `json:"restore_ok"`
	ContentOK  bool   `json:"content_ok"`
	Bytes      int64  `json:"bytes"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// DatabaseDrillsResource mirrors internal/api's databaseDrillsResponse.
type DatabaseDrillsResource struct {
	Database string                  `json:"database"`
	Keep     int                     `json:"keep"`
	Drills   []DatabaseDrillResource `json:"drills"`
}

// GetDatabaseDrillSchedule calls GET /api/v1/databases/{name}/drill-schedule.
func (c *Client) GetDatabaseDrillSchedule(ctx context.Context, name string) (DatabaseDrillScheduleResource, error) {
	return getJSON[DatabaseDrillScheduleResource](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/drill-schedule")
}

// SetDatabaseDrillSchedule calls PUT /api/v1/databases/{name}/drill-schedule with every as "off", "default" or a cadence like "7d".
func (c *Client) SetDatabaseDrillSchedule(ctx context.Context, name, every string) (DatabaseDrillScheduleResource, error) {
	var out DatabaseDrillScheduleResource
	err := c.do(ctx, http.MethodPut, "/api/v1/databases/"+PathEscape(name)+"/drill-schedule", map[string]string{"every": every}, &out)
	return out, err
}

// ListDatabaseDrills calls GET /api/v1/databases/{name}/drills.
func (c *Client) ListDatabaseDrills(ctx context.Context, name string) (DatabaseDrillsResource, error) {
	return getJSON[DatabaseDrillsResource](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/drills")
}

// RestoreProofResource mirrors internal/api's restoreProofResource.
type RestoreProofResource struct {
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	State          string `json:"state"`
	LastPassedAt   string `json:"last_passed_at,omitempty"`
	LastDrillAt    string `json:"last_drill_at,omitempty"`
	LastDrillState string `json:"last_drill_status,omitempty"`
	LatestBackupID string `json:"latest_backup_id,omitempty"`
	RPOSeconds     int64  `json:"rpo_seconds,omitempty"`
}

// RestoreProof mirrors internal/api's restoreProofResponse.
type RestoreProof struct {
	App           string                 `json:"app"`
	State         string                 `json:"state"`
	Proven        int                    `json:"proven"`
	Total         int                    `json:"total"`
	LastProvenAt  string                 `json:"last_proven_at,omitempty"`
	IntervalHours int                    `json:"interval_hours"`
	RPOSeconds    int64                  `json:"rpo_seconds,omitempty"`
	LocalOnly     bool                   `json:"local_only,omitempty"`
	Resources     []RestoreProofResource `json:"resources"`
}

// GetAppRestoreProof calls GET /api/v1/apps/{name}/restore-proof.
func (c *Client) GetAppRestoreProof(ctx context.Context, app string) (RestoreProof, error) {
	return getJSON[RestoreProof](ctx, c, "/api/v1/apps/"+PathEscape(app)+"/restore-proof")
}
