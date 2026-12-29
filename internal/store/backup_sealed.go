package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrVolumeBackupPolicyNotFound means no policy was ever set for the volume.
var ErrVolumeBackupPolicyNotFound = errors.New("store: volume backup policy not found")

// VolumeQuiescePause is the quiesce mode that pauses the app container.
const VolumeQuiescePause = "pause"

// VolumeBackupPolicy is a volume's grandfather-father-son retention counts
// and consistency hooks. A zero value means no extra policy.
type VolumeBackupPolicy struct {
	ServiceName   string
	VolumeName    string
	RetainDaily   int
	RetainWeekly  int
	RetainMonthly int
	PreHook       string
	PostHook      string
	Quiesce       string
	// Excludes are paths relative to the volume root that its backups leave out.
	Excludes  []string
	UpdatedAt string
}

// joinExcludes stores one path per line; validated paths cannot hold a newline.
func joinExcludes(paths []string) string { return strings.Join(paths, "\n") }

func splitExcludes(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// HasRetention reports whether any grandfather-father-son count is set.
func (p VolumeBackupPolicy) HasRetention() bool {
	return p.RetainDaily > 0 || p.RetainWeekly > 0 || p.RetainMonthly > 0
}

// SetVolumeBackupPolicy upserts a volume's policy.
func (db *DB) SetVolumeBackupPolicy(ctx context.Context, p VolumeBackupPolicy) error {
	if p.UpdatedAt == "" {
		p.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO volume_backup_policies (service_name, volume_name, retain_daily, retain_weekly, retain_monthly, pre_hook, post_hook, quiesce, excludes, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (service_name, volume_name) DO UPDATE SET
			retain_daily = excluded.retain_daily,
			retain_weekly = excluded.retain_weekly,
			retain_monthly = excluded.retain_monthly,
			pre_hook = excluded.pre_hook,
			post_hook = excluded.post_hook,
			quiesce = excluded.quiesce,
			excludes = excluded.excludes,
			updated_at = excluded.updated_at
	`, p.ServiceName, p.VolumeName, p.RetainDaily, p.RetainWeekly, p.RetainMonthly, p.PreHook, p.PostHook, p.Quiesce, joinExcludes(p.Excludes), p.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: set volume backup policy %q/%q: %w", p.ServiceName, p.VolumeName, err)
	}
	return nil
}

// GetVolumeBackupPolicy returns a volume's policy or ErrVolumeBackupPolicyNotFound.
func (db *DB) GetVolumeBackupPolicy(ctx context.Context, serviceName, volumeName string) (VolumeBackupPolicy, error) {
	var p VolumeBackupPolicy
	var excludes string
	err := db.QueryRowContext(ctx, `
		SELECT service_name, volume_name, retain_daily, retain_weekly, retain_monthly, pre_hook, post_hook, quiesce, excludes, updated_at
		FROM volume_backup_policies WHERE service_name = ? AND volume_name = ?
	`, serviceName, volumeName).Scan(&p.ServiceName, &p.VolumeName, &p.RetainDaily, &p.RetainWeekly, &p.RetainMonthly, &p.PreHook, &p.PostHook, &p.Quiesce, &excludes, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return VolumeBackupPolicy{}, ErrVolumeBackupPolicyNotFound
	}
	if err != nil {
		return VolumeBackupPolicy{}, fmt.Errorf("store: get volume backup policy %q/%q: %w", serviceName, volumeName, err)
	}
	p.Excludes = splitExcludes(excludes)
	return p, nil
}

// SetBackupExcludes records the paths a backup was told to leave out.
func (db *DB) SetBackupExcludes(ctx context.Context, id string, paths []string) error {
	res, err := db.ExecContext(ctx, `UPDATE backup_history SET excludes = ? WHERE id = ?`, joinExcludes(paths), id)
	if err != nil {
		return fmt.Errorf("store: set backup excludes %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBackupHistoryNotFound
	}
	return nil
}

// GetBackupExcludes returns the paths a backup left out, none for backups older than the column.
func (db *DB) GetBackupExcludes(ctx context.Context, id string) ([]string, error) {
	var excludes string
	err := db.QueryRowContext(ctx, `SELECT excludes FROM backup_history WHERE id = ?`, id).Scan(&excludes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBackupHistoryNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get backup excludes %q: %w", id, err)
	}
	return splitExcludes(excludes), nil
}

// SetBackupPostHook records the post-hook a volume backup was taken with, empty when it had none.
func (db *DB) SetBackupPostHook(ctx context.Context, id, hook string) error {
	res, err := db.ExecContext(ctx, `UPDATE backup_history SET post_hook = ? WHERE id = ?`, hook, id)
	if err != nil {
		return fmt.Errorf("store: set backup post hook %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBackupHistoryNotFound
	}
	return nil
}

// GetBackupPostHook returns the post-hook a backup was taken with; known is false for backups older than the column.
func (db *DB) GetBackupPostHook(ctx context.Context, id string) (hook string, known bool, err error) {
	var h sql.NullString
	err = db.QueryRowContext(ctx, `SELECT post_hook FROM backup_history WHERE id = ?`, id).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, ErrBackupHistoryNotFound
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get backup post hook %q: %w", id, err)
	}
	return h.String, h.Valid, nil
}

// OwedPostHook is a post-hook that still has to run in the app's container.
type OwedPostHook struct {
	ServiceName string
	VolumeName  string
	PostHook    string
	Attempts    int
}

// OwePostHook records that a post-hook has to run; owing it again starts its attempts over.
func (db *DB) OwePostHook(ctx context.Context, h OwedPostHook) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO backup_owed_post_hooks (service_name, volume_name, post_hook, owed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (service_name, volume_name, post_hook) DO UPDATE SET attempts = 0, owed_at = excluded.owed_at
	`, h.ServiceName, h.VolumeName, h.PostHook, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: owe post hook of %q/%q: %w", h.ServiceName, h.VolumeName, err)
	}
	return nil
}

// ClaimOwedPostHook counts one attempt and reports false when the hook is no longer owed.
func (db *DB) ClaimOwedPostHook(ctx context.Context, h OwedPostHook) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE backup_owed_post_hooks SET attempts = attempts + 1 WHERE service_name = ? AND volume_name = ? AND post_hook = ?`, h.ServiceName, h.VolumeName, h.PostHook)
	if err != nil {
		return false, fmt.Errorf("store: claim post hook of %q/%q: %w", h.ServiceName, h.VolumeName, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: claim post hook of %q/%q: %w", h.ServiceName, h.VolumeName, err)
	}
	return n > 0, nil
}

// ClearOwedPostHook removes a post-hook that ran.
func (db *DB) ClearOwedPostHook(ctx context.Context, h OwedPostHook) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM backup_owed_post_hooks WHERE service_name = ? AND volume_name = ? AND post_hook = ?`, h.ServiceName, h.VolumeName, h.PostHook); err != nil {
		return fmt.Errorf("store: clear post hook of %q/%q: %w", h.ServiceName, h.VolumeName, err)
	}
	return nil
}

// ListOwedPostHooks returns every post-hook that still has to run, oldest first.
func (db *DB) ListOwedPostHooks(ctx context.Context) ([]OwedPostHook, error) {
	rows, err := db.QueryContext(ctx, `SELECT service_name, volume_name, post_hook, attempts FROM backup_owed_post_hooks ORDER BY owed_at, service_name, volume_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list owed post hooks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []OwedPostHook
	for rows.Next() {
		var h OwedPostHook
		if err := rows.Scan(&h.ServiceName, &h.VolumeName, &h.PostHook, &h.Attempts); err != nil {
			return nil, fmt.Errorf("store: scan owed post hook: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// SetBackupEmpty labels a backup that held no files.
func (db *DB) SetBackupEmpty(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `UPDATE backup_history SET empty = 1 WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: mark backup %q empty: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBackupHistoryNotFound
	}
	return nil
}

// SetBackupSealInfo records how a succeeded backup object was encoded and its
// content manifest.
func (db *DB) SetBackupSealInfo(ctx context.Context, id, codec, manifestDigest string, files, bytes int64) error {
	res, err := db.ExecContext(ctx, `
		UPDATE backup_history SET codec = ?, manifest_digest = ?, manifest_files = ?, manifest_bytes = ?
		WHERE id = ?
	`, codec, manifestDigest, files, bytes, id)
	if err != nil {
		return fmt.Errorf("store: set backup seal info %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBackupHistoryNotFound
	}
	return nil
}

const backupHistoryColumns = `id, database_name, resource_kind, service_name, volume_name, target_id, object_key, size_bytes, ` + runStatusColumn + `, error, started_at, finished_at, checksum_sha256, codec, manifest_digest, manifest_files, manifest_bytes, instance_id, empty`

// ListSucceededVolumeBackups returns every succeeded backup of one volume,
// newest first, with no paging: retention needs the whole set.
func (db *DB) ListSucceededVolumeBackups(ctx context.Context, serviceName, volumeName string) ([]BackupHistory, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+backupHistoryColumns+`
		FROM backup_history
		WHERE resource_kind = 'volume' AND service_name = ?1 AND volume_name = ?2 AND status = ?3 AND instr(object_key, ?4) = 0
		AND `+currentVolumeBackupSQL+`
		ORDER BY started_at DESC
	`, serviceName, volumeName, BackupStatusSucceeded, ContinuousCopyMarker)
	if err != nil {
		return nil, fmt.Errorf("store: list succeeded backups for %q/%q: %w", serviceName, volumeName, err)
	}
	defer func() { _ = rows.Close() }()
	return scanBackupHistoryRows(rows)
}

// ListRunningBackups returns backup rows still marked running that started
// before cutoff: attempts the control plane lost track of.
func (db *DB) ListRunningBackups(ctx context.Context, startedBefore time.Time) ([]BackupHistory, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+backupHistoryColumns+`
		FROM backup_history WHERE status = 'running' AND started_at < ? ORDER BY started_at
	`, startedBefore.UTC().Format(time.RFC3339))
	if err != nil {
		return nil, fmt.Errorf("store: list running backups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanBackupHistoryRows(rows)
}

// ListSucceededBackups returns every succeeded backup newest first, for the
// per-resource health rollup.
func (db *DB) ListSucceededBackups(ctx context.Context) ([]BackupHistory, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+backupHistoryColumns+`
		FROM backup_history WHERE status = ? ORDER BY started_at DESC
	`, BackupStatusSucceeded)
	if err != nil {
		return nil, fmt.Errorf("store: list succeeded backups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanBackupHistoryRows(rows)
}

// ListNewestSucceededBackups returns only the newest succeeded backup of each database or volume, so periodic drill checks do not scan all history.
func (db *DB) ListNewestSucceededBackups(ctx context.Context) ([]BackupHistory, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+backupHistoryColumns+` FROM backup_history WHERE id IN (
			SELECT id FROM (
				SELECT id, ROW_NUMBER() OVER (
					PARTITION BY resource_kind, COALESCE(database_name, ''), COALESCE(service_name, ''), COALESCE(volume_name, '')
					ORDER BY started_at DESC) AS rn
				FROM backup_history WHERE status = ? AND instr(object_key, ?) = 0
			) WHERE rn = 1)
	`, BackupStatusSucceeded, ContinuousCopyMarker)
	if err != nil {
		return nil, fmt.Errorf("store: list newest succeeded backups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanBackupHistoryRows(rows)
}

// Drill statuses and triggers.
const (
	DrillStatusRunning = "running"
	DrillStatusPassed  = "passed"
	DrillStatusFailed  = "failed"

	DrillTriggerManual    = "manual"
	DrillTriggerScheduled = "scheduled"
)

// BackupDrill is one restore drill attempt.
type BackupDrill struct {
	ID              string
	BackupHistoryID string
	ResourceKind    string
	DatabaseName    string
	ServiceName     string
	VolumeName      string
	TargetID        string
	Trigger         string
	Status          string
	Stage           string
	ObjectOK        bool
	ChecksumOK      bool
	RestoreOK       bool
	ContentOK       bool
	Files           int64
	Bytes           int64
	DurationMS      int64
	Error           string
	StartedAt       string
	FinishedAt      string
}

// StartBackupDrill writes a running drill row.
func (db *DB) StartBackupDrill(ctx context.Context, d BackupDrill) error {
	if d.Trigger == "" {
		d.Trigger = DrillTriggerManual
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO backup_drills (id, backup_history_id, resource_kind, database_name, service_name, volume_name, target_id, trigger, status, stage, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'start', ?)
	`, d.ID, d.BackupHistoryID, d.ResourceKind, d.DatabaseName, d.ServiceName, d.VolumeName, d.TargetID, d.Trigger, DrillStatusRunning, d.StartedAt)
	if err != nil {
		return fmt.Errorf("store: start backup drill %q: %w", d.ID, err)
	}
	return nil
}

// PruneBackupDrills deletes finished drills that started before cutoff, always keeping the newest result
// of each resource so the health and alert state survives. A canceled or running drill is not a result.
func (db *DB) PruneBackupDrills(ctx context.Context, cutoff string) (int64, error) {
	res, err := db.ExecContext(ctx, `
		DELETE FROM backup_drills WHERE status != ? AND started_at < ? AND (`+runCanceled+` OR EXISTS (
			SELECT 1 FROM (SELECT * FROM backup_drills WHERE status != ? AND NOT `+runCanceled+`) n WHERE n.resource_kind = backup_drills.resource_kind
			AND n.database_name = backup_drills.database_name AND n.service_name = backup_drills.service_name
			AND n.volume_name = backup_drills.volume_name AND n.started_at > backup_drills.started_at))
	`, DrillStatusRunning, cutoff, DrillStatusRunning)
	if err != nil {
		return 0, fmt.Errorf("store: prune backup drills: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// FinishBackupDrill records a drill's final outcome.
func (db *DB) FinishBackupDrill(ctx context.Context, d BackupDrill) error {
	res, err := db.ExecContext(ctx, `
		UPDATE backup_drills SET status = ?, stage = ?, object_ok = ?, checksum_ok = ?, restore_ok = ?, content_ok = ?,
			files = ?, bytes = ?, duration_ms = ?, error = ?, finished_at = ?
		WHERE id = ?
	`, d.Status, d.Stage, d.ObjectOK, d.ChecksumOK, d.RestoreOK, d.ContentOK, d.Files, d.Bytes, d.DurationMS, d.Error, d.FinishedAt, d.ID)
	if err != nil {
		return fmt.Errorf("store: finish backup drill %q: %w", d.ID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: finish backup drill %q: not found", d.ID)
	}
	return nil
}

const backupDrillColumns = `id, backup_history_id, resource_kind, database_name, service_name, volume_name, target_id, trigger, ` + runStatusColumn + `, stage, object_ok, checksum_ok, restore_ok, content_ok, files, bytes, duration_ms, error, started_at, finished_at`

func scanBackupDrills(rows *sql.Rows) ([]BackupDrill, error) {
	var out []BackupDrill
	for rows.Next() {
		var d BackupDrill
		if err := rows.Scan(&d.ID, &d.BackupHistoryID, &d.ResourceKind, &d.DatabaseName, &d.ServiceName, &d.VolumeName, &d.TargetID, &d.Trigger, &d.Status, &d.Stage, &d.ObjectOK, &d.ChecksumOK, &d.RestoreOK, &d.ContentOK, &d.Files, &d.Bytes, &d.DurationMS, &d.Error, &d.StartedAt, &d.FinishedAt); err != nil {
			return nil, fmt.Errorf("scan backup drill: %w", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetBackupDrill returns one drill or a wrapped sql.ErrNoRows.
func (db *DB) GetBackupDrill(ctx context.Context, id string) (BackupDrill, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+backupDrillColumns+` FROM backup_drills WHERE id = ?`, id)
	if err != nil {
		return BackupDrill{}, fmt.Errorf("store: get backup drill %q: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	out, err := scanBackupDrills(rows)
	if err != nil {
		return BackupDrill{}, fmt.Errorf("store: get backup drill %q: %w", id, err)
	}
	if len(out) == 0 {
		return BackupDrill{}, fmt.Errorf("store: get backup drill %q: %w", id, sql.ErrNoRows)
	}
	return out[0], nil
}

// ListBackupDrills returns drills newest first. serviceName, volumeName and
// databaseName narrow to one resource when non-empty.
func (db *DB) ListBackupDrills(ctx context.Context, serviceName, volumeName, databaseName string, limit int) ([]BackupDrill, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+backupDrillColumns+` FROM backup_drills
		WHERE (? = '' OR service_name = ?) AND (? = '' OR volume_name = ?) AND (? = '' OR database_name = ?)
		ORDER BY started_at DESC LIMIT ?
	`, serviceName, serviceName, volumeName, volumeName, databaseName, databaseName, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list backup drills: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanBackupDrills(rows)
}

// BackupTargetProtection is the last bucket protection probe of a target.
type BackupTargetProtection struct {
	TargetID   string
	ObjectLock bool
	LockMode   string
	Versioning string
	CanDelete  bool
	ProbeError string
	CheckedAt  string
}

// SetBackupTargetProtection upserts a probe result.
func (db *DB) SetBackupTargetProtection(ctx context.Context, p BackupTargetProtection) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO backup_target_protection (target_id, object_lock, lock_mode, versioning, can_delete, probe_error, checked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (target_id) DO UPDATE SET object_lock = excluded.object_lock, lock_mode = excluded.lock_mode,
			versioning = excluded.versioning, can_delete = excluded.can_delete, probe_error = excluded.probe_error, checked_at = excluded.checked_at
	`, p.TargetID, p.ObjectLock, p.LockMode, p.Versioning, p.CanDelete, p.ProbeError, p.CheckedAt)
	if err != nil {
		return fmt.Errorf("store: set backup target protection %q: %w", p.TargetID, err)
	}
	return nil
}

// ListBackupTargetProtection returns every stored probe.
func (db *DB) ListBackupTargetProtection(ctx context.Context) ([]BackupTargetProtection, error) {
	rows, err := db.QueryContext(ctx, `SELECT target_id, object_lock, lock_mode, versioning, can_delete, probe_error, checked_at FROM backup_target_protection`)
	if err != nil {
		return nil, fmt.Errorf("store: list backup target protection: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BackupTargetProtection
	for rows.Next() {
		var p BackupTargetProtection
		if err := rows.Scan(&p.TargetID, &p.ObjectLock, &p.LockMode, &p.Versioning, &p.CanDelete, &p.ProbeError, &p.CheckedAt); err != nil {
			return nil, fmt.Errorf("store: scan backup target protection: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
