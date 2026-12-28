package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrExternalBackupNotFound is returned when there is no such schedule or run.
var ErrExternalBackupNotFound = errors.New("store: external database backup not found")

// ExternalDatabaseBackup is the backup schedule of one external database.
type ExternalDatabaseBackup struct {
	Name       string
	TargetID   string
	Schedule   string
	Timezone   string
	Retain     int
	RetainDays int
	Paused     bool
}

// ExternalDatabaseBackupRun is one backup attempt and its latest restore test.
type ExternalDatabaseBackupRun struct {
	ID            string
	Name          string
	TargetID      string
	ObjectKey     string
	Codec         string
	EngineVersion string
	Status        string
	SizeBytes     int64
	Checksum      string
	Error         string
	StartedAt     string
	FinishedAt    string
	TestStatus    string
	TestDetail    string
	TestedAt      string
}

const externalBackupColumns = `name, target_id, schedule, timezone, retain, retain_days, paused`

func scanExternalBackup(row interface{ Scan(...any) error }) (ExternalDatabaseBackup, error) {
	// ref: 264dda022c83
	var b ExternalDatabaseBackup
	err := row.Scan(&b.Name, &b.TargetID, &b.Schedule, &b.Timezone, &b.Retain, &b.RetainDays, &b.Paused)
	return b, err
}

// UpsertExternalDatabaseBackup creates or replaces a schedule.
func (db *DB) UpsertExternalDatabaseBackup(ctx context.Context, b ExternalDatabaseBackup) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO external_database_backups (`+externalBackupColumns+`, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET target_id = excluded.target_id, schedule = excluded.schedule,
			timezone = excluded.timezone, retain = excluded.retain, retain_days = excluded.retain_days,
			paused = excluded.paused, updated_at = excluded.updated_at
	`, b.Name, b.TargetID, b.Schedule, b.Timezone, b.Retain, b.RetainDays, b.Paused, nowRFC3339())
	if err != nil {
		return fmt.Errorf("store: save external database backup %q: %w", b.Name, err)
	}
	return nil
}

// GetExternalDatabaseBackup returns a schedule or ErrExternalBackupNotFound.
func (db *DB) GetExternalDatabaseBackup(ctx context.Context, name string) (*ExternalDatabaseBackup, error) {
	b, err := scanExternalBackup(db.QueryRowContext(ctx, `SELECT `+externalBackupColumns+` FROM external_database_backups WHERE name = ?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrExternalBackupNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get external database backup %q: %w", name, err)
	}
	return &b, nil
}

// ListExternalDatabaseBackups returns every schedule.
func (db *DB) ListExternalDatabaseBackups(ctx context.Context) ([]ExternalDatabaseBackup, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+externalBackupColumns+` FROM external_database_backups ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list external database backups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ExternalDatabaseBackup
	for rows.Next() {
		b, err := scanExternalBackup(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan external database backup: %w", err)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// DeleteExternalDatabaseBackup removes a schedule; run history is kept.
func (db *DB) DeleteExternalDatabaseBackup(ctx context.Context, name string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM external_database_backups WHERE name = ?`, name)
	if err != nil {
		return fmt.Errorf("store: delete external database backup %q: %w", name, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExternalBackupNotFound
	}
	return nil
}

const externalBackupRunColumns = `id, name, target_id, object_key, codec, engine_version, status, size_bytes,
	checksum, error, started_at, finished_at, test_status, test_detail, tested_at`

func scanExternalBackupRun(row interface{ Scan(...any) error }) (ExternalDatabaseBackupRun, error) {
	var r ExternalDatabaseBackupRun
	err := row.Scan(&r.ID, &r.Name, &r.TargetID, &r.ObjectKey, &r.Codec, &r.EngineVersion, &r.Status, &r.SizeBytes,
		&r.Checksum, &r.Error, &r.StartedAt, &r.FinishedAt, &r.TestStatus, &r.TestDetail, &r.TestedAt)
	return r, err
}

// StartExternalDatabaseBackupRun records a run before any data moves.
func (db *DB) StartExternalDatabaseBackupRun(ctx context.Context, r ExternalDatabaseBackupRun) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO external_database_backup_runs (id, name, target_id, object_key, codec, status, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, r.ID, r.Name, r.TargetID, r.ObjectKey, r.Codec, BackupStatusRunning, r.StartedAt)
	if err != nil {
		return fmt.Errorf("store: start external backup run %q: %w", r.ID, err)
	}
	return nil
}

// FinishExternalDatabaseBackupRun stores a run's outcome.
func (db *DB) FinishExternalDatabaseBackupRun(ctx context.Context, r ExternalDatabaseBackupRun) error {
	_, err := db.ExecContext(ctx, `
		UPDATE external_database_backup_runs
		SET status = ?, engine_version = ?, size_bytes = ?, checksum = ?, error = ?, finished_at = ?
		WHERE id = ?
	`, r.Status, r.EngineVersion, r.SizeBytes, r.Checksum, r.Error, r.FinishedAt, r.ID)
	if err != nil {
		return fmt.Errorf("store: finish external backup run %q: %w", r.ID, err)
	}
	return nil
}

// SetExternalDatabaseBackupTest stores the latest restore test of a run.
func (db *DB) SetExternalDatabaseBackupTest(ctx context.Context, id, status, detail, testedAt string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE external_database_backup_runs SET test_status = ?, test_detail = ?, tested_at = ? WHERE id = ?
	`, status, detail, testedAt, id)
	if err != nil {
		return fmt.Errorf("store: record external restore test %q: %w", id, err)
	}
	return nil
}

// GetExternalDatabaseBackupRun returns one run of name.
func (db *DB) GetExternalDatabaseBackupRun(ctx context.Context, name, id string) (*ExternalDatabaseBackupRun, error) {
	r, err := scanExternalBackupRun(db.QueryRowContext(ctx,
		`SELECT `+externalBackupRunColumns+` FROM external_database_backup_runs WHERE name = ? AND id = ?`, name, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrExternalBackupNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get external backup run %q: %w", id, err)
	}
	return &r, nil
}

// ListExternalDatabaseBackupRuns returns the newest runs first; limit <= 0 returns all.
func (db *DB) ListExternalDatabaseBackupRuns(ctx context.Context, name string, limit int) ([]ExternalDatabaseBackupRun, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := db.QueryContext(ctx, `SELECT `+externalBackupRunColumns+`
		FROM external_database_backup_runs WHERE name = ? ORDER BY started_at DESC, id DESC LIMIT ?`, name, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list external backup runs of %q: %w", name, err)
	}
	defer func() { _ = rows.Close() }()
	var out []ExternalDatabaseBackupRun
	for rows.Next() {
		r, err := scanExternalBackupRun(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan external backup run: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteExternalDatabaseBackupRun removes one history row.
func (db *DB) DeleteExternalDatabaseBackupRun(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM external_database_backup_runs WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete external backup run %q: %w", id, err)
	}
	return nil
}

// FailInterruptedExternalRuns closes runs and tests a restart cut off.
func (db *DB) FailInterruptedExternalRuns(ctx context.Context) error {
	now := nowRFC3339()
	if _, err := db.ExecContext(ctx, `UPDATE external_database_backup_runs SET status = ?, error = 'interrupted by a restart', finished_at = ? WHERE status = ?`,
		BackupStatusFailed, now, BackupStatusRunning); err != nil {
		return fmt.Errorf("store: close interrupted external runs: %w", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE external_database_backup_runs SET test_status = 'failed', test_detail = 'interrupted by a restart', tested_at = ? WHERE test_status = 'running'`, now); err != nil {
		return fmt.Errorf("store: close interrupted external restore tests: %w", err)
	}
	return nil
}
