package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
)

// Errors of scheduled SQL.
var (
	ErrSQLScheduleNotFound = errors.New("store: sql schedule not found")
	ErrSQLScheduleExists   = errors.New("store: a sql schedule with this name already exists")
	ErrSQLScheduleLimit    = errors.New("store: database has the most sql schedules it may have")
)

// States of one scheduled SQL run.
const (
	SQLRunRunning     = "running"
	SQLRunSucceeded   = "succeeded"
	SQLRunFailed      = "failed"
	SQLRunTimedOut    = "timed_out"
	SQLRunUnknown     = "unknown"
	SQLRunSkipped     = "skipped"
	SQLRunMissed      = "missed"
	SQLRunInterrupted = "interrupted"
)

// Reasons the store itself writes on a run.
const (
	sqlRunReasonOverlap     = "the previous run was still going"
	sqlRunReasonInterrupted = "the control plane stopped during this run, so the statement may or may not have been applied"

	// SQLSchedulePausedUnsure pauses a write schedule whose last change was not confirmed, so it cannot stack a second one on top.
	SQLSchedulePausedUnsure = "the last run may or may not have changed data; check the data, then resume"
)

// DatabaseSQLSchedule is one statement on a cron schedule (migrations/3984). The statement and its
// mode never change after creation, so what runs is always what was confirmed.
type DatabaseSQLSchedule struct {
	ID            string
	DatabaseName  string
	Name          string
	PrincipalType string
	PrincipalID   string
	SQL           string
	Fingerprint   string
	Writes        bool
	Cron          string
	Timezone      string
	Enabled       bool
	PausedReason  string
	LastDue       time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// DatabaseSQLRun is one occurrence of a schedule. A nil RowCount means the engine reported no rows.
type DatabaseSQLRun struct {
	ID         string
	ScheduleID string
	DueAt      time.Time
	Status     string
	Reason     string
	RowCount   *int
	Truncated  bool
	Sample     string
	DurationMs int64
	StartedAt  time.Time
	FinishedAt time.Time
}

const sqlScheduleCols = `id, database_name, name, principal_type, principal_id, sql_text, fingerprint, writes, cron, timezone, enabled, paused_reason, last_due, created_at, updated_at`

func scanSQLSchedule(row interface{ Scan(...any) error }) (DatabaseSQLSchedule, error) {
	// ref: c32fc7e1bcd3
	var s DatabaseSQLSchedule
	var due int64
	var created, updated string
	if err := row.Scan(&s.ID, &s.DatabaseName, &s.Name, &s.PrincipalType, &s.PrincipalID, &s.SQL, &s.Fingerprint, &s.Writes, &s.Cron, &s.Timezone, &s.Enabled, &s.PausedReason, &due, &created, &updated); err != nil {
		return DatabaseSQLSchedule{}, err
	}
	s.LastDue = time.Unix(due, 0).UTC()
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	s.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return s, nil
}

// CreateDatabaseSQLSchedule saves a new schedule. The database check, the cap (maxPerDB) and the write
// share one transaction with database deletion, so a schedule cannot outlive its database.
func (db *DB) CreateDatabaseSQLSchedule(ctx context.Context, s DatabaseSQLSchedule, maxPerDB int) (DatabaseSQLSchedule, error) {
	id, err := newQueryID("ss_")
	if err != nil {
		return DatabaseSQLSchedule{}, err
	}
	now := time.Now().UTC()
	s.ID, s.Enabled, s.PausedReason, s.LastDue, s.CreatedAt, s.UpdatedAt = id, true, "", now.Truncate(time.Second), now, now
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DatabaseSQLSchedule{}, fmt.Errorf("store: create sql schedule: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The no-op write takes the write lock first, so the checks below cannot interleave with a delete.
	res, err := tx.ExecContext(ctx, `UPDATE desired_databases SET name = name WHERE name = ?`, s.DatabaseName)
	if err != nil {
		return DatabaseSQLSchedule{}, fmt.Errorf("store: create sql schedule: lock database: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return DatabaseSQLSchedule{}, ErrDatabaseNotFound
	}
	var count, same int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(principal_type = ? AND principal_id = ? AND name = ?), 0) FROM database_sql_schedules WHERE database_name = ?
	`, s.PrincipalType, s.PrincipalID, s.Name, s.DatabaseName).Scan(&count, &same); err != nil {
		return DatabaseSQLSchedule{}, fmt.Errorf("store: create sql schedule: count: %w", err)
	}
	if same > 0 {
		return DatabaseSQLSchedule{}, ErrSQLScheduleExists
	}
	if count >= maxPerDB {
		return DatabaseSQLSchedule{}, ErrSQLScheduleLimit
	}
	stamp := now.Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `INSERT INTO database_sql_schedules (`+sqlScheduleCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, '', ?, ?, ?)`,
		s.ID, s.DatabaseName, s.Name, s.PrincipalType, s.PrincipalID, s.SQL, s.Fingerprint, s.Writes, s.Cron, s.Timezone, s.LastDue.Unix(), stamp, stamp); err != nil {
		return DatabaseSQLSchedule{}, fmt.Errorf("store: create sql schedule: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return DatabaseSQLSchedule{}, fmt.Errorf("store: create sql schedule: commit: %w", err)
	}
	return s, nil
}

// GetDatabaseSQLSchedule loads one schedule of a database.
func (db *DB) GetDatabaseSQLSchedule(ctx context.Context, database, id string) (DatabaseSQLSchedule, error) {
	s, err := scanSQLSchedule(db.QueryRowContext(ctx, `SELECT `+sqlScheduleCols+` FROM database_sql_schedules WHERE id = ? AND database_name = ?`, id, database))
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseSQLSchedule{}, ErrSQLScheduleNotFound
	}
	if err != nil {
		return DatabaseSQLSchedule{}, fmt.Errorf("store: load sql schedule %q: %w", id, err)
	}
	return s, nil
}

// ListDatabaseSQLSchedules returns the schedules of one database by name, or every enabled
// schedule, longest waiting first, when database is empty.
func (db *DB) ListDatabaseSQLSchedules(ctx context.Context, database string) ([]DatabaseSQLSchedule, error) {
	q, args := `SELECT `+sqlScheduleCols+` FROM database_sql_schedules WHERE enabled = 1 ORDER BY last_due, id`, []any{}
	if database != "" {
		q, args = `SELECT `+sqlScheduleCols+` FROM database_sql_schedules WHERE database_name = ? ORDER BY name, id`, []any{database}
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list sql schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []DatabaseSQLSchedule{}
	for rows.Next() {
		s, err := scanSQLSchedule(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan sql schedule: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list sql schedules: %w", err)
	}
	return out, nil
}

// PauseDatabaseSQLSchedule stops a schedule and records why.
func (db *DB) PauseDatabaseSQLSchedule(ctx context.Context, database, id, reason string) error {
	return db.updateSQLSchedule(ctx, id, `UPDATE database_sql_schedules SET enabled = 0, paused_reason = ?, updated_at = ? WHERE id = ? AND database_name = ?`,
		reason, time.Now().UTC().Format(time.RFC3339Nano), id, database)
}

// ResumeDatabaseSQLSchedule starts a paused schedule again from now; occurrences that passed while
// it was paused are not made up. A schedule that is already on is left alone.
func (db *DB) ResumeDatabaseSQLSchedule(ctx context.Context, database, id string, now time.Time) error {
	return db.updateSQLSchedule(ctx, id, `
		UPDATE database_sql_schedules SET last_due = CASE WHEN enabled = 1 THEN last_due ELSE MAX(last_due, ?) END,
			enabled = 1, paused_reason = '', updated_at = ? WHERE id = ? AND database_name = ?
	`, now.Unix(), now.UTC().Format(time.RFC3339Nano), id, database)
}

// DeleteDatabaseSQLSchedule removes a schedule and its runs.
func (db *DB) DeleteDatabaseSQLSchedule(ctx context.Context, database, id string) error {
	return db.updateSQLSchedule(ctx, id, `DELETE FROM database_sql_schedules WHERE id = ? AND database_name = ?`, id, database)
}

func (db *DB) updateSQLSchedule(ctx context.Context, id, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: change sql schedule %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSQLScheduleNotFound
	}
	return nil
}

// ClaimDatabaseSQLRun takes one occurrence for running, or records it as run.Status says. It moves
// last_due and inserts the run in one transaction, so an occurrence is taken once. A run that would
// overlap a running one is stored as skipped. claimed is false when the schedule is paused, gone or already past it.
func (db *DB) ClaimDatabaseSQLRun(ctx context.Context, run DatabaseSQLRun, keep int) (out DatabaseSQLRun, claimed bool, err error) {
	if run.ID, err = newQueryID("sr_"); err != nil {
		return DatabaseSQLRun{}, false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DatabaseSQLRun{}, false, fmt.Errorf("store: claim sql run: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE database_sql_schedules SET last_due = ? WHERE id = ? AND enabled = 1 AND last_due < ?`, run.DueAt.Unix(), run.ScheduleID, run.DueAt.Unix())
	if err != nil {
		return DatabaseSQLRun{}, false, fmt.Errorf("store: claim sql run of %q: %w", run.ScheduleID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return DatabaseSQLRun{}, false, nil
	}
	if run.Status == SQLRunRunning {
		var busy int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM database_sql_runs WHERE schedule_id = ? AND status = ?`, run.ScheduleID, SQLRunRunning).Scan(&busy); err != nil {
			return DatabaseSQLRun{}, false, fmt.Errorf("store: claim sql run of %q: check overlap: %w", run.ScheduleID, err)
		}
		if busy > 0 {
			run.Status, run.Reason = SQLRunSkipped, sqlRunReasonOverlap
		}
	}
	finished := ""
	if run.Status != SQLRunRunning {
		run.FinishedAt = run.StartedAt
		finished = run.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO database_sql_runs (id, schedule_id, due_at, status, reason, started_at, finished_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.ScheduleID, run.DueAt.Unix(), run.Status, run.Reason, run.StartedAt.UTC().Format(time.RFC3339Nano), finished); err != nil {
		return DatabaseSQLRun{}, false, fmt.Errorf("store: insert sql run of %q: %w", run.ScheduleID, err)
	}
	if err := trimSQLRuns(ctx, tx, run.ScheduleID, keep); err != nil {
		return DatabaseSQLRun{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return DatabaseSQLRun{}, false, fmt.Errorf("store: claim sql run of %q: commit: %w", run.ScheduleID, err)
	}
	return run, true, nil
}

// FinishDatabaseSQLRun stores the outcome of a running run, pauses a write schedule whose change is in doubt and trims the
// history to keep rows, all or nothing. The sample can hold a stored credential, so it is masked here.
func (db *DB) FinishDatabaseSQLRun(ctx context.Context, run DatabaseSQLRun, keep int) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: finish sql run %q: begin: %w", run.ID, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE database_sql_runs SET status = ?, reason = ?, row_count = ?, truncated = ?, sample = ?, duration_ms = ?, finished_at = ?
		WHERE id = ? AND status = ?
	`, run.Status, run.Reason, run.RowCount, run.Truncated, secretmask.Mask(run.Sample), run.DurationMs, run.FinishedAt.UTC().Format(time.RFC3339Nano), run.ID, SQLRunRunning)
	if err != nil {
		return fmt.Errorf("store: finish sql run %q: %w", run.ID, err)
	}
	if n, _ := res.RowsAffected(); n > 0 && (run.Status == SQLRunUnknown || run.Status == SQLRunInterrupted) {
		if _, err := tx.ExecContext(ctx, `
			UPDATE database_sql_schedules SET enabled = 0, paused_reason = ?, updated_at = ? WHERE id = ? AND writes = 1 AND enabled = 1
		`, SQLSchedulePausedUnsure, time.Now().UTC().Format(time.RFC3339Nano), run.ScheduleID); err != nil {
			return fmt.Errorf("store: finish sql run %q: pause schedule: %w", run.ID, err)
		}
	}
	if err := trimSQLRuns(ctx, tx, run.ScheduleID, keep); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: finish sql run %q: commit: %w", run.ID, err)
	}
	return nil
}

// trimSQLRuns keeps a schedule's newest runs and never drops one that is still running.
func trimSQLRuns(ctx context.Context, ex *sql.Tx, scheduleID string, keep int) error {
	if _, err := ex.ExecContext(ctx, `
		DELETE FROM database_sql_runs WHERE schedule_id = ? AND status <> ? AND id NOT IN (
			SELECT id FROM database_sql_runs WHERE schedule_id = ? ORDER BY due_at DESC LIMIT ?)
	`, scheduleID, SQLRunRunning, scheduleID, max(keep, 1)); err != nil {
		return fmt.Errorf("store: trim sql runs of %q: %w", scheduleID, err)
	}
	return nil
}

// InterruptedSQLRun is a run closed without a known outcome, with the schedule it belongs to.
type InterruptedSQLRun struct {
	Schedule DatabaseSQLSchedule
	Run      DatabaseSQLRun
}

// InterruptDatabaseSQLRuns closes running runs that are not in active, the ones this process still works on, and pauses
// the write schedules among them. They are never run again. It returns what it closed, so the caller can audit it.
func (db *DB) InterruptDatabaseSQLRuns(ctx context.Context, now time.Time, active []string) ([]InterruptedSQLRun, error) {
	stale, args := `status = ?`, []any{SQLRunRunning}
	if len(active) > 0 {
		stale += ` AND id NOT IN (?` + strings.Repeat(`, ?`, len(active)-1) + `)`
		for _, id := range active {
			args = append(args, id)
		}
	}
	// Most checks find nothing, so look before taking the write lock.
	closed, err := db.staleSQLRuns(ctx, now, stale, args)
	if err != nil || len(closed) == 0 {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: interrupt sql runs: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stamp := now.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `
		UPDATE database_sql_schedules SET enabled = 0, paused_reason = ?, updated_at = ?
		WHERE writes = 1 AND enabled = 1 AND id IN (SELECT schedule_id FROM database_sql_runs WHERE `+stale+`)
	`, append([]any{SQLSchedulePausedUnsure, stamp}, args...)...); err != nil {
		return nil, fmt.Errorf("store: interrupt sql runs: pause schedules: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE database_sql_runs SET status = ?, reason = ?, finished_at = ? WHERE `+stale,
		append([]any{SQLRunInterrupted, sqlRunReasonInterrupted, stamp}, args...)...); err != nil {
		return nil, fmt.Errorf("store: interrupt sql runs: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: interrupt sql runs: commit: %w", err)
	}
	return closed, nil
}

func (db *DB) staleSQLRuns(ctx context.Context, now time.Time, stale string, args []any) ([]InterruptedSQLRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, schedule_id, due_at, started_at FROM database_sql_runs WHERE `+stale, args...)
	if err != nil {
		return nil, fmt.Errorf("store: find stale sql runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []InterruptedSQLRun
	for rows.Next() {
		r := DatabaseSQLRun{Status: SQLRunInterrupted, Reason: sqlRunReasonInterrupted, FinishedAt: now.UTC()}
		var due int64
		var started string
		if err := rows.Scan(&r.ID, &r.ScheduleID, &due, &started); err != nil {
			return nil, fmt.Errorf("store: scan stale sql run: %w", err)
		}
		r.DueAt = time.Unix(due, 0).UTC()
		r.StartedAt, _ = time.Parse(time.RFC3339Nano, started)
		out = append(out, InterruptedSQLRun{Run: r})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: find stale sql runs: %w", err)
	}
	_ = rows.Close()
	for i := range out {
		id := out[i].Run.ScheduleID
		if out[i].Schedule, err = scanSQLSchedule(db.QueryRowContext(ctx, `SELECT `+sqlScheduleCols+` FROM database_sql_schedules WHERE id = ?`, id)); err != nil {
			return nil, fmt.Errorf("store: load schedule %q of a stale sql run: %w", id, err)
		}
	}
	return out, nil
}

// ListDatabaseSQLRuns returns a schedule's runs, newest first.
func (db *DB) ListDatabaseSQLRuns(ctx context.Context, scheduleID string, limit int) ([]DatabaseSQLRun, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, schedule_id, due_at, status, reason, row_count, truncated, sample, duration_ms, started_at, finished_at
		FROM database_sql_runs WHERE schedule_id = ? ORDER BY due_at DESC LIMIT ?
	`, scheduleID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list sql runs of %q: %w", scheduleID, err)
	}
	defer func() { _ = rows.Close() }()
	out := []DatabaseSQLRun{}
	for rows.Next() {
		var r DatabaseSQLRun
		var due int64
		var count sql.NullInt64
		var started, finished string
		if err := rows.Scan(&r.ID, &r.ScheduleID, &due, &r.Status, &r.Reason, &count, &r.Truncated, &r.Sample, &r.DurationMs, &started, &finished); err != nil {
			return nil, fmt.Errorf("store: scan sql run: %w", err)
		}
		r.DueAt = time.Unix(due, 0).UTC()
		if count.Valid {
			n := int(count.Int64)
			r.RowCount = &n
		}
		r.StartedAt, _ = time.Parse(time.RFC3339Nano, started)
		r.FinishedAt, _ = time.Parse(time.RFC3339Nano, finished)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list sql runs of %q: %w", scheduleID, err)
	}
	return out, nil
}
