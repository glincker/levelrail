package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PendingVolumeProtection is one newly attached volume the scheduler has not looked at yet.
type PendingVolumeProtection struct {
	ServiceName string
	DockerName  string
}

// ListPendingVolumeProtections returns up to limit newly attached volumes.
func (db *DB) ListPendingVolumeProtections(ctx context.Context, limit int) ([]PendingVolumeProtection, error) {
	// ref: 6aa7cff6befc
	rows, err := db.QueryContext(ctx, `SELECT service_name, docker_name FROM volume_protect_pending ORDER BY service_name, docker_name LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list pending volume protections: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PendingVolumeProtection
	for rows.Next() {
		var p PendingVolumeProtection
		if err := rows.Scan(&p.ServiceName, &p.DockerName); err != nil {
			return nil, fmt.Errorf("store: scan pending volume protection: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list pending volume protections: %w", err)
	}
	return out, nil
}

// DeletePendingVolumeProtection drops one volume from the queue.
func (db *DB) DeletePendingVolumeProtection(ctx context.Context, p PendingVolumeProtection) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM volume_protect_pending WHERE service_name = ? AND docker_name = ?`, p.ServiceName, p.DockerName); err != nil {
		return fmt.Errorf("store: delete pending volume protection: %w", err)
	}
	return nil
}

// HasPendingVolumeProtections reports whether any attached volume is waiting.
func (db *DB) HasPendingVolumeProtections(ctx context.Context) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM volume_protect_pending)`).Scan(&n); err != nil {
		return false, fmt.Errorf("store: count pending volume protections: %w", err)
	}
	return n > 0, nil
}

// LastVolumeBackupStart is when a volume's newest backup attempt started; false if it never ran.
func (db *DB) LastVolumeBackupStart(ctx context.Context, serviceName, volumeName string) (time.Time, bool, error) {
	var at sql.NullString
	err := db.QueryRowContext(ctx, `SELECT MAX(started_at) FROM backup_history WHERE resource_kind = ? AND service_name = ? AND volume_name = ? AND instr(object_key, ?) = 0`,
		BackupResourceKindVolume, serviceName, volumeName, ContinuousCopyMarker).Scan(&at)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("store: last volume backup of %q %q: %w", serviceName, volumeName, err)
	}
	t, perr := time.Parse(time.RFC3339, at.String)
	return t, at.Valid && perr == nil, nil
}

// RepositoryCheck is the last maintenance run of one incremental repository.
type RepositoryCheck struct {
	TargetID  string
	LastRunAt time.Time
	Subset    int
	LastError string
}

// ListIncrementalRepositoryTargets returns the targets that hold incremental snapshots.
func (db *DB) ListIncrementalRepositoryTargets(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT target_id FROM backup_history WHERE object_key LIKE 'restic:%' AND status = ? AND target_id IS NOT NULL ORDER BY target_id`, BackupStatusSucceeded)
	if err != nil {
		return nil, fmt.Errorf("store: list incremental repositories: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan incremental repository: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list incremental repositories: %w", err)
	}
	return out, nil
}

// GetRepositoryCheck returns the zero value for a repository never maintained.
func (db *DB) GetRepositoryCheck(ctx context.Context, targetID string) (RepositoryCheck, error) {
	c := RepositoryCheck{TargetID: targetID}
	var at string
	err := db.QueryRowContext(ctx, `SELECT last_run_at, subset, last_error FROM restic_repo_checks WHERE target_id = ?`, targetID).Scan(&at, &c.Subset, &c.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("store: get repository check %q: %w", targetID, err)
	}
	c.LastRunAt, _ = time.Parse(time.RFC3339, at)
	return c, nil
}

// SaveRepositoryCheck records one maintenance run.
func (db *DB) SaveRepositoryCheck(ctx context.Context, c RepositoryCheck) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO restic_repo_checks (target_id, last_run_at, subset, last_error) VALUES (?, ?, ?, ?)
		ON CONFLICT (target_id) DO UPDATE SET last_run_at = excluded.last_run_at, subset = excluded.subset, last_error = excluded.last_error`,
		c.TargetID, c.LastRunAt.UTC().Format(time.RFC3339), c.Subset, c.LastError); err != nil {
		return fmt.Errorf("store: save repository check %q: %w", c.TargetID, err)
	}
	return nil
}

// ListFailedRepositoryChecks returns repositories whose latest check failed.
func (db *DB) ListFailedRepositoryChecks(ctx context.Context) ([]RepositoryCheck, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.target_id, c.last_run_at, c.subset, c.last_error FROM restic_repo_checks c
		JOIN backup_targets t ON t.id = c.target_id AND t.deleted_at = '' WHERE c.last_error != '' ORDER BY c.target_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list failed repository checks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RepositoryCheck
	for rows.Next() {
		var c RepositoryCheck
		var at string
		if err := rows.Scan(&c.TargetID, &at, &c.Subset, &c.LastError); err != nil {
			return nil, fmt.Errorf("store: scan failed repository check: %w", err)
		}
		c.LastRunAt, _ = time.Parse(time.RFC3339, at)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list failed repository checks: %w", err)
	}
	return out, nil
}
