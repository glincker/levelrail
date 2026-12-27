package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Mail backup schedule run states.
const (
	MailBackupRunRunning   = "running"
	MailBackupRunSucceeded = "succeeded"
	MailBackupRunFailed    = "failed"
)

// MailBackupSchedule is one mail app's backup schedule. AnchorAt and LastRunAt
// are RFC3339Nano UTC; LastRunAt is empty until the schedule has run.
type MailBackupSchedule struct {
	App        string
	Enabled    bool
	Cron       string
	Keep       int
	AnchorAt   string
	LastRunAt  string
	LastStatus string
	LastError  string
}

const mailBackupScheduleColumns = `app, enabled, cron, keep, anchor_at, last_run_at, last_status, last_error`

func scanMailBackupSchedule(row interface{ Scan(dest ...any) error }) (MailBackupSchedule, error) {
	// ref: 08a5b7f816d9
	var s MailBackupSchedule
	var enabled int
	err := row.Scan(&s.App, &enabled, &s.Cron, &s.Keep, &s.AnchorAt, &s.LastRunAt, &s.LastStatus, &s.LastError)
	s.Enabled = enabled != 0
	return s, err
}

// GetMailBackupSchedule returns the app's schedule, false when none is saved.
func (db *DB) GetMailBackupSchedule(ctx context.Context, app string) (MailBackupSchedule, bool, error) {
	s, err := scanMailBackupSchedule(db.QueryRowContext(ctx, `SELECT `+mailBackupScheduleColumns+` FROM mail_backup_schedules WHERE app = ?`, app))
	if errors.Is(err, sql.ErrNoRows) {
		return MailBackupSchedule{}, false, nil
	}
	if err != nil {
		return MailBackupSchedule{}, false, fmt.Errorf("store: get mail backup schedule: %w", err)
	}
	return s, true, nil
}

// ListEnabledMailBackupSchedules returns every enabled schedule.
func (db *DB) ListEnabledMailBackupSchedules(ctx context.Context) ([]MailBackupSchedule, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+mailBackupScheduleColumns+` FROM mail_backup_schedules WHERE enabled = 1 ORDER BY app`)
	if err != nil {
		return nil, fmt.Errorf("store: list mail backup schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []MailBackupSchedule
	for rows.Next() {
		s, err := scanMailBackupSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan mail backup schedule: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate mail backup schedules: %w", err)
	}
	return out, nil
}

// SaveMailBackupSchedule upserts the operator-set fields and counts the next
// run from now. The last run result is kept.
func (db *DB) SaveMailBackupSchedule(ctx context.Context, s MailBackupSchedule, now time.Time) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO mail_backup_schedules (app, enabled, cron, keep, anchor_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(app) DO UPDATE SET enabled = excluded.enabled, cron = excluded.cron,
			keep = excluded.keep, anchor_at = excluded.anchor_at`,
		s.App, boolInt(s.Enabled), s.Cron, s.Keep, statusTime(now))
	if err != nil {
		return fmt.Errorf("store: save mail backup schedule: %w", err)
	}
	return nil
}

// ClaimMailBackupRun marks a due run as started. It reports false when the
// schedule changed or another caller claimed it since anchor was read.
func (db *DB) ClaimMailBackupRun(ctx context.Context, app, anchor string, now time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `
		UPDATE mail_backup_schedules SET anchor_at = ?, last_run_at = ?, last_status = ?, last_error = ''
		WHERE app = ? AND anchor_at = ? AND enabled = 1`,
		statusTime(now), statusTime(now), MailBackupRunRunning, app, anchor)
	if err != nil {
		return false, fmt.Errorf("store: claim mail backup run: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: claim mail backup run: %w", err)
	}
	return n > 0, nil
}

// ReleaseMailBackupRun puts a claim back when the run could not start, so it stays due.
func (db *DB) ReleaseMailBackupRun(ctx context.Context, prev MailBackupSchedule, claimedAt time.Time) error {
	_, err := db.ExecContext(ctx, `
		UPDATE mail_backup_schedules SET anchor_at = ?, last_run_at = ?, last_status = ?, last_error = ?
		WHERE app = ? AND anchor_at = ?`,
		prev.AnchorAt, prev.LastRunAt, prev.LastStatus, prev.LastError, prev.App, statusTime(claimedAt))
	if err != nil {
		return fmt.Errorf("store: release mail backup run: %w", err)
	}
	return nil
}

// FinishMailBackupRun records how the last claimed run ended.
func (db *DB) FinishMailBackupRun(ctx context.Context, app, status, message string) error {
	_, err := db.ExecContext(ctx, `UPDATE mail_backup_schedules SET last_status = ?, last_error = ? WHERE app = ?`, status, message, app)
	if err != nil {
		return fmt.Errorf("store: finish mail backup run: %w", err)
	}
	return nil
}

// DisableMailBackupSchedule turns a schedule off and records why.
func (db *DB) DisableMailBackupSchedule(ctx context.Context, app, reason string) error {
	_, err := db.ExecContext(ctx, `UPDATE mail_backup_schedules SET enabled = 0, last_error = ? WHERE app = ?`, reason, app)
	if err != nil {
		return fmt.Errorf("store: disable mail backup schedule: %w", err)
	}
	return nil
}
