package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Errors of branch refreshes.
var (
	ErrBranchRefreshNotFound = errors.New("store: branch refresh schedule not found")
	ErrBranchRefreshRunning  = errors.New("store: a refresh of this branch is already running")
)

// States of one refresh run.
const (
	BranchRefreshRunning     = "running"
	BranchRefreshSucceeded   = "succeeded"
	BranchRefreshFailed      = "failed"
	BranchRefreshUnknown     = "unknown"
	BranchRefreshSkipped     = "skipped"
	BranchRefreshMissed      = "missed"
	BranchRefreshInterrupted = "interrupted"
)

// What started a refresh run.
const (
	BranchRefreshBySchedule = "schedule"
	BranchRefreshByHand     = "manual"
)

const (
	branchRefreshReasonOverlap     = "the previous refresh was still going"
	branchRefreshReasonInterrupted = "the control plane stopped during this refresh; the branch holds either its old data or the complete new copy"
)

// DatabaseBranchRefresh is the refresh schedule of one branch (migrations/4016).
type DatabaseBranchRefresh struct {
	BranchID      string
	PrincipalType string
	PrincipalID   string
	Cron          string
	Timezone      string
	Enabled       bool
	PausedReason  string
	// KnownColumns are the parent's columns when the schedule was saved. A new one without a masking rule pauses it.
	KnownColumns []string
	// NewColumns are the columns that paused the schedule.
	NewColumns []string
	LastDue    time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// DatabaseBranchRefreshRun is one refresh of a branch, scheduled or started by hand.
type DatabaseBranchRefreshRun struct {
	ID             string
	BranchID       string
	StartedBy      string
	PrincipalType  string
	PrincipalID    string
	DueAt          time.Time
	Status         string
	Reason         string
	RulesetVersion int
	DurationMs     int64
	StartedAt      time.Time
	FinishedAt     time.Time
}

const branchRefreshCols = `branch_id, principal_type, principal_id, cron, timezone, enabled, paused_reason, known_columns, new_columns, last_due, created_at, updated_at`

func scanBranchRefresh(row branchScanner) (DatabaseBranchRefresh, error) {
	// ref: 0b3f1cee63ea
	var s DatabaseBranchRefresh
	var due int64
	var known, added, created, updated string
	if err := row.Scan(&s.BranchID, &s.PrincipalType, &s.PrincipalID, &s.Cron, &s.Timezone, &s.Enabled, &s.PausedReason, &known, &added, &due, &created, &updated); err != nil {
		return DatabaseBranchRefresh{}, err
	}
	// An unreadable list counts as empty, so every column without a rule is new and the schedule pauses.
	_ = json.Unmarshal([]byte(known), &s.KnownColumns)
	_ = json.Unmarshal([]byte(added), &s.NewColumns)
	s.LastDue = time.Unix(due, 0).UTC()
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	s.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return s, nil
}

func encodeColumns(names []string) (string, error) {
	if len(names) == 0 {
		return "[]", nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return "", fmt.Errorf("store: encode columns of branch refresh: %w", err)
	}
	return string(raw), nil
}

// SaveDatabaseBranchRefresh creates or replaces the schedule of a branch. An occurrence already claimed is never
// opened again, because last_due only moves forward.
func (db *DB) SaveDatabaseBranchRefresh(ctx context.Context, s DatabaseBranchRefresh) (DatabaseBranchRefresh, error) {
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	s.UpdatedAt = now
	known, err := encodeColumns(s.KnownColumns)
	if err != nil {
		return DatabaseBranchRefresh{}, err
	}
	added, err := encodeColumns(s.NewColumns)
	if err != nil {
		return DatabaseBranchRefresh{}, err
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO database_branch_refreshes (`+branchRefreshCols+`)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM database_branches WHERE id = ?)
		ON CONFLICT (branch_id) DO UPDATE SET principal_type = excluded.principal_type, principal_id = excluded.principal_id,
			cron = excluded.cron, timezone = excluded.timezone, enabled = excluded.enabled, paused_reason = excluded.paused_reason,
			known_columns = excluded.known_columns, new_columns = excluded.new_columns,
			last_due = MAX(last_due, excluded.last_due), updated_at = excluded.updated_at
	`, s.BranchID, s.PrincipalType, s.PrincipalID, s.Cron, s.Timezone, s.Enabled, s.PausedReason, known, added, s.LastDue.Unix(),
		s.CreatedAt.UTC().Format(time.RFC3339Nano), now.Format(time.RFC3339Nano), s.BranchID)
	if err != nil {
		return DatabaseBranchRefresh{}, fmt.Errorf("store: save refresh of branch %q: %w", s.BranchID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return DatabaseBranchRefresh{}, ErrDatabaseBranchNotFound
	}
	return db.GetDatabaseBranchRefresh(ctx, s.BranchID)
}

// GetDatabaseBranchRefresh loads the schedule of one branch.
func (db *DB) GetDatabaseBranchRefresh(ctx context.Context, branchID string) (DatabaseBranchRefresh, error) {
	s, err := scanBranchRefresh(db.QueryRowContext(ctx, `SELECT `+branchRefreshCols+` FROM database_branch_refreshes WHERE branch_id = ?`, branchID))
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseBranchRefresh{}, ErrBranchRefreshNotFound
	}
	if err != nil {
		return DatabaseBranchRefresh{}, fmt.Errorf("store: load refresh of branch %q: %w", branchID, err)
	}
	return s, nil
}

// ListDatabaseBranchRefreshes returns every enabled schedule, longest waiting first.
func (db *DB) ListDatabaseBranchRefreshes(ctx context.Context) ([]DatabaseBranchRefresh, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+branchRefreshCols+` FROM database_branch_refreshes WHERE enabled = 1 ORDER BY last_due, branch_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list branch refreshes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []DatabaseBranchRefresh{}
	for rows.Next() {
		s, err := scanBranchRefresh(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan branch refresh: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list branch refreshes: %w", err)
	}
	return out, nil
}

// HasDatabaseBranchRefreshWork is true with an enabled schedule or a run that has not ended.
func (db *DB) HasDatabaseBranchRefreshWork(ctx context.Context) (bool, error) {
	var has bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM database_branch_refreshes WHERE enabled = 1)
		OR EXISTS (SELECT 1 FROM database_branch_refresh_runs WHERE status = ?)`, BranchRefreshRunning).Scan(&has)
	if err != nil {
		return false, fmt.Errorf("store: look for branch refresh work: %w", err)
	}
	return has, nil
}

// PauseDatabaseBranchRefresh stops a schedule and records why, with the new columns set on s. A schedule saved again since s was read is left on.
func (db *DB) PauseDatabaseBranchRefresh(ctx context.Context, s DatabaseBranchRefresh, reason string) error {
	added, err := encodeColumns(s.NewColumns)
	if err != nil {
		return err
	}
	return db.changeBranchRefresh(ctx, s.BranchID, `UPDATE database_branch_refreshes SET enabled = 0, paused_reason = ?, new_columns = ?, updated_at = ? WHERE branch_id = ? AND updated_at = ?`,
		reason, added, time.Now().UTC().Format(time.RFC3339Nano), s.BranchID, s.UpdatedAt.UTC().Format(time.RFC3339Nano))
}

// DeleteDatabaseBranchRefresh removes the schedule and keeps the run history.
func (db *DB) DeleteDatabaseBranchRefresh(ctx context.Context, branchID string) error {
	return db.changeBranchRefresh(ctx, branchID, `DELETE FROM database_branch_refreshes WHERE branch_id = ?`, branchID)
}

func (db *DB) changeBranchRefresh(ctx context.Context, branchID, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("store: change refresh of branch %q: %w", branchID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBranchRefreshNotFound
	}
	return nil
}

// ClaimDatabaseBranchRefreshRun takes one refresh for running, or records it as run.Status says. A scheduled run moves
// last_due in the same transaction, so an occurrence is taken once; claimed is false when the schedule is paused, gone or
// past it. An overlap is stored as skipped for a scheduled run and refused with ErrBranchRefreshRunning for a manual one.
func (db *DB) ClaimDatabaseBranchRefreshRun(ctx context.Context, run DatabaseBranchRefreshRun, keep int) (out DatabaseBranchRefreshRun, claimed bool, err error) {
	if run.ID, err = newQueryID("brr_"); err != nil {
		return DatabaseBranchRefreshRun{}, false, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DatabaseBranchRefreshRun{}, false, fmt.Errorf("store: claim branch refresh: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if run.StartedBy == BranchRefreshBySchedule {
		res, err := tx.ExecContext(ctx, `UPDATE database_branch_refreshes SET last_due = ? WHERE branch_id = ? AND enabled = 1 AND last_due < ?`, run.DueAt.Unix(), run.BranchID, run.DueAt.Unix())
		if err != nil {
			return DatabaseBranchRefreshRun{}, false, fmt.Errorf("store: claim refresh of branch %q: %w", run.BranchID, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return DatabaseBranchRefreshRun{}, false, nil
		}
	}
	if run.Status == BranchRefreshRunning {
		var busy int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM database_branch_refresh_runs WHERE branch_id = ? AND status = ?`, run.BranchID, BranchRefreshRunning).Scan(&busy); err != nil {
			return DatabaseBranchRefreshRun{}, false, fmt.Errorf("store: claim refresh of branch %q: check overlap: %w", run.BranchID, err)
		}
		if busy > 0 && run.StartedBy != BranchRefreshBySchedule {
			return DatabaseBranchRefreshRun{}, false, ErrBranchRefreshRunning
		}
		if busy > 0 {
			run.Status, run.Reason = BranchRefreshSkipped, branchRefreshReasonOverlap
		}
	}
	finished := ""
	if run.Status != BranchRefreshRunning {
		run.FinishedAt = run.StartedAt
		finished = run.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO database_branch_refresh_runs (id, branch_id, started_by, principal_type, principal_id, due_at, status, reason, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, run.ID, run.BranchID, run.StartedBy, run.PrincipalType, run.PrincipalID, run.DueAt.Unix(), run.Status, run.Reason,
		run.StartedAt.UTC().Format(time.RFC3339Nano), finished); err != nil {
		return DatabaseBranchRefreshRun{}, false, fmt.Errorf("store: insert refresh of branch %q: %w", run.BranchID, err)
	}
	if err := trimBranchRefreshRuns(ctx, tx, run.BranchID, keep); err != nil {
		return DatabaseBranchRefreshRun{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return DatabaseBranchRefreshRun{}, false, fmt.Errorf("store: claim refresh of branch %q: commit: %w", run.BranchID, err)
	}
	return run, true, nil
}

// FinishDatabaseBranchRefreshRun stores the outcome of a running run. A run that went away with its branch is no error.
func (db *DB) FinishDatabaseBranchRefreshRun(ctx context.Context, run DatabaseBranchRefreshRun) error {
	if _, err := db.ExecContext(ctx, `
		UPDATE database_branch_refresh_runs SET status = ?, reason = ?, ruleset_version = ?, duration_ms = ?, finished_at = ? WHERE id = ? AND status = ?
	`, run.Status, run.Reason, run.RulesetVersion, run.DurationMs, run.FinishedAt.UTC().Format(time.RFC3339Nano), run.ID, BranchRefreshRunning); err != nil {
		return fmt.Errorf("store: finish branch refresh %q: %w", run.ID, err)
	}
	return nil
}

func trimBranchRefreshRuns(ctx context.Context, tx *sql.Tx, branchID string, keep int) error {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM database_branch_refresh_runs WHERE branch_id = ? AND status <> ? AND id NOT IN (
			SELECT id FROM database_branch_refresh_runs WHERE branch_id = ? ORDER BY started_at DESC LIMIT ?)
	`, branchID, BranchRefreshRunning, branchID, max(keep, 1)); err != nil {
		return fmt.Errorf("store: trim refreshes of branch %q: %w", branchID, err)
	}
	return nil
}

// InterruptDatabaseBranchRefreshRuns closes running runs that are not in active, the ones this process still works on.
func (db *DB) InterruptDatabaseBranchRefreshRuns(ctx context.Context, now time.Time, active []string) (int64, error) {
	args := []any{BranchRefreshInterrupted, branchRefreshReasonInterrupted, now.UTC().Format(time.RFC3339Nano), BranchRefreshRunning}
	q := `UPDATE database_branch_refresh_runs SET status = ?, reason = ?, finished_at = ? WHERE status = ?`
	if len(active) > 0 {
		q += ` AND id NOT IN (?` + strings.Repeat(`, ?`, len(active)-1) + `)`
		for _, id := range active {
			args = append(args, id)
		}
	}
	res, err := db.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, fmt.Errorf("store: interrupt branch refreshes: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListDatabaseBranchRefreshRuns returns the runs of a branch, newest first.
func (db *DB) ListDatabaseBranchRefreshRuns(ctx context.Context, branchID string, limit int) ([]DatabaseBranchRefreshRun, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, branch_id, started_by, principal_type, principal_id, due_at, status, reason, ruleset_version, duration_ms, started_at, finished_at
		FROM database_branch_refresh_runs WHERE branch_id = ? ORDER BY started_at DESC LIMIT ?
	`, branchID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list refreshes of branch %q: %w", branchID, err)
	}
	defer func() { _ = rows.Close() }()
	out := []DatabaseBranchRefreshRun{}
	for rows.Next() {
		var r DatabaseBranchRefreshRun
		var due int64
		var started, finished string
		if err := rows.Scan(&r.ID, &r.BranchID, &r.StartedBy, &r.PrincipalType, &r.PrincipalID, &due, &r.Status, &r.Reason, &r.RulesetVersion, &r.DurationMs, &started, &finished); err != nil {
			return nil, fmt.Errorf("store: scan branch refresh run: %w", err)
		}
		r.DueAt = time.Unix(due, 0).UTC()
		r.StartedAt, _ = time.Parse(time.RFC3339Nano, started)
		r.FinishedAt, _ = time.Parse(time.RFC3339Nano, finished)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list refreshes of branch %q: %w", branchID, err)
	}
	return out, nil
}

// GetDatabaseBranchByID returns the branch row a schedule belongs to.
func (db *DB) GetDatabaseBranchByID(ctx context.Context, id string) (DatabaseBranch, error) {
	return db.getDatabaseBranchByID(ctx, id)
}

// MarkDatabaseBranchRefreshed records on the branch row what copy it holds now. from is the temporary copy that was
// loaded. It refuses a branch that is protected or no longer ready.
func (db *DB) MarkDatabaseBranchRefreshed(ctx context.Context, id string, from DatabaseBranch, now string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE database_branches SET ruleset_id = ?, ruleset_version = ?, state_reason = ?, size_bytes = ?, size_measured_at = ?, branched_at = ?, updated_at = ?
		WHERE id = ? AND state = 'ready' AND protected = 0
	`, from.RulesetID, from.RulesetVersion, from.StateReason, from.SizeBytes, from.SizeMeasuredAt, from.BranchedAt, now, id)
	if err != nil {
		return fmt.Errorf("store: mark branch %q refreshed: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDatabaseBranchStateRace
	}
	return nil
}
