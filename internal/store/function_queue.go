package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrFunctionQueueChanged means the waiting calls differ from what a drop was confirmed for.
var ErrFunctionQueueChanged = errors.New("store: function queue changed since it was shown")

// Notes of calls a person gave up; a bulk retry leaves them out.
const (
	FunctionDroppedNote = "given up: dropped by a person"
	FunctionSkippedNote = "given up: skipped by a person"
)

// orphanedCall marks, as max_attempts, a call that was in flight when its app was hard deleted.
const orphanedCall = -1

// dropFunctionCalls removes a deleted app's calls, so a later app of the name never receives them.
func dropFunctionCalls(ctx context.Context, tx *sql.Tx, name string) error {
	// ref: eb2436103ecd
	if _, err := tx.ExecContext(ctx, `DELETE FROM function_invocations WHERE function = ? AND status <> ?`, name, FunctionInvocationRunning); err != nil {
		return fmt.Errorf("function calls: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE function_invocations SET max_attempts = ? WHERE function = ?`, orphanedCall, name); err != nil {
		return fmt.Errorf("function calls in flight: %w", err)
	}
	return nil
}

// dropOrphanedCall removes a call that outlived its app and reports whether it did.
func (db *DB) dropOrphanedCall(ctx context.Context, id string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM function_invocations WHERE id = ? AND max_attempts = ?`, id, orphanedCall)
	if err != nil {
		return false, fmt.Errorf("store: drop orphaned function invocation %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FunctionQueueSummary counts one function's calls without reading any body.
type FunctionQueueSummary struct {
	Waiting        int
	Running        int
	GivenUpRecent  int
	GivenUp        int
	Retryable      int
	OldestWaiting  time.Time
	NewestWaiting  string
	LastGiveUpNote string
}

// ListDueFunctions names the functions that have a call ready to send.
func (db *DB) ListDueFunctions(ctx context.Context, now time.Time) ([]string, error) {
	return db.functionNames(ctx, `SELECT DISTINCT function FROM function_invocations WHERE status = ? AND next_attempt_at <= ? ORDER BY function`,
		FunctionInvocationQueued, fmtTS(now))
}

// ListFunctionQueueNames names the functions with waiting calls or calls given up since.
func (db *DB) ListFunctionQueueNames(ctx context.Context, since time.Time) ([]string, error) {
	return db.functionNames(ctx, `SELECT DISTINCT function FROM function_invocations
		WHERE status = ? OR (status = ? AND updated_at >= ?) ORDER BY function`,
		FunctionInvocationQueued, FunctionInvocationDead, fmtTS(since))
}

func (db *DB) functionNames(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list queued functions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("store: list queued functions: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ClaimFunctionInvocationFor marks fn's earliest received due call running and counts the attempt.
func (db *DB) ClaimFunctionInvocationFor(ctx context.Context, fn string, now time.Time) (FunctionInvocation, bool, error) {
	row := db.QueryRowContext(ctx, `
		UPDATE function_invocations SET status = ?, attempts = attempts + 1, updated_at = ?
		WHERE status = ? AND id = (SELECT id FROM function_invocations WHERE function = ? AND status = ? AND next_attempt_at <= ? ORDER BY rowid LIMIT 1)
		RETURNING `+functionInvocationCols, FunctionInvocationRunning, fmtTS(now), FunctionInvocationQueued, fn, FunctionInvocationQueued, fmtTS(now))
	inv, err := scanFunctionInvocation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return FunctionInvocation{}, false, nil
	}
	if err != nil {
		return FunctionInvocation{}, false, fmt.Errorf("store: claim function invocation of %q: %w", fn, err)
	}
	return inv, true, nil
}

// ReturnFunctionInvocation puts a claimed call that was never sent back, without using up a try.
func (db *DB) ReturnFunctionInvocation(ctx context.Context, id string, now time.Time) error {
	if gone, err := db.dropOrphanedCall(ctx, id); err != nil || gone {
		return err
	}
	_, err := db.ExecContext(ctx, `UPDATE function_invocations SET status = ?, attempts = MAX(attempts - 1, 0), updated_at = ?
		WHERE id = ? AND status = ?`, FunctionInvocationQueued, fmtTS(now), id, FunctionInvocationRunning)
	if err != nil {
		return fmt.Errorf("store: return function invocation %q: %w", id, err)
	}
	return nil
}

// where is always one of the fixed clauses of the callers below, never input.
func (db *DB) giveUp(ctx context.Context, fn, note string, now time.Time, where string, args ...any) (int, error) {
	all := append([]any{FunctionInvocationDead, note, fmtTS(now), fn, FunctionInvocationQueued}, args...)
	query := `UPDATE function_invocations SET status = ?, last_error = ?, updated_at = ? WHERE function = ? AND status = ?` + where
	res, err := db.ExecContext(ctx, query, all...)
	if err != nil {
		return 0, fmt.Errorf("store: give up queued calls of %q: %w", fn, err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// GiveUpFunctionQueue moves every waiting call of fn to the dead letters.
func (db *DB) GiveUpFunctionQueue(ctx context.Context, fn, note string, now time.Time) (int, error) {
	return db.giveUp(ctx, fn, note, now, "")
}

// GiveUpFunctionOverflow gives up the oldest waiting calls of fn beyond keep.
func (db *DB) GiveUpFunctionOverflow(ctx context.Context, fn string, keep int, note string, now time.Time) (int, error) {
	return db.giveUp(ctx, fn, note, now, ` AND rowid IN (SELECT rowid FROM function_invocations
		WHERE function = ? AND status = ? ORDER BY rowid DESC LIMIT -1 OFFSET ?)`, fn, FunctionInvocationQueued, keep)
}

// GiveUpFunctionOlderThan gives up the waiting calls of fn that have been due since before cutoff.
// The due time, not the arrival time, so a retried old call gets a full wait again.
func (db *DB) GiveUpFunctionOlderThan(ctx context.Context, fn string, cutoff time.Time, note string, now time.Time) (int, error) {
	return db.giveUp(ctx, fn, note, now, ` AND next_attempt_at < ?`, fmtTS(cutoff))
}

// SkipFunctionInvocation gives up one waiting call of fn, the oldest when id is empty, and returns its id.
func (db *DB) SkipFunctionInvocation(ctx context.Context, fn, id, note string, now time.Time) (string, error) {
	var got string
	err := db.QueryRowContext(ctx, `
		UPDATE function_invocations SET status = ?, last_error = ?, updated_at = ?
		WHERE status = ? AND id = (SELECT id FROM function_invocations WHERE function = ? AND status = ? AND (? = '' OR id = ?) ORDER BY rowid LIMIT 1)
		RETURNING id`, FunctionInvocationDead, note, fmtTS(now), FunctionInvocationQueued, fn, FunctionInvocationQueued, id, id).Scan(&got)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrFunctionInvocationNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: skip function invocation of %q: %w", fn, err)
	}
	return got, nil
}

// DropSeenFunctionQueue gives up the waiting calls up to upToID, only if there are still expect of them.
func (db *DB) DropSeenFunctionQueue(ctx context.Context, fn, upToID string, expect int, note string, now time.Time) (int, error) {
	res, err := db.ExecContext(ctx, `
		WITH seen AS (SELECT rowid AS r FROM function_invocations WHERE function = ? AND status = ?
			AND rowid <= (SELECT rowid FROM function_invocations WHERE id = ? AND function = ?))
		UPDATE function_invocations SET status = ?, last_error = ?, updated_at = ?
		WHERE rowid IN (SELECT r FROM seen) AND (SELECT COUNT(*) FROM seen) = ?
	`, fn, FunctionInvocationQueued, upToID, fn, FunctionInvocationDead, note, fmtTS(now), expect)
	if err != nil {
		return 0, fmt.Errorf("store: drop queued calls of %q: %w", fn, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, ErrFunctionQueueChanged
	}
	return int(n), nil
}

// ReleaseFunctionQueue makes fn's waiting calls due now, skipping their retry pauses.
func (db *DB) ReleaseFunctionQueue(ctx context.Context, fn string, now time.Time) (int, error) {
	res, err := db.ExecContext(ctx, `UPDATE function_invocations SET next_attempt_at = ?, updated_at = ?
		WHERE function = ? AND status = ? AND next_attempt_at > ?`, fmtTS(now), fmtTS(now), fn, FunctionInvocationQueued, fmtTS(now))
	if err != nil {
		return 0, fmt.Errorf("store: release queued calls of %q: %w", fn, err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// RetryDeadFunctionQueue queues fn's given up calls again, oldest first, only if there are still
// expect of them. It fills the queue up to limit (0 is no limit) and reports how many are left.
func (db *DB) RetryDeadFunctionQueue(ctx context.Context, fn string, expect, limit int, now time.Time) (retried, left int, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("store: retry given up calls of %q: %w", fn, err)
	}
	defer func() { _ = tx.Rollback() }()
	var dead, open int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(status = ? AND last_error NOT IN (?, ?)), 0), COALESCE(SUM(status IN (?, ?)), 0)
		FROM function_invocations WHERE function = ?`, FunctionInvocationDead, FunctionDroppedNote, FunctionSkippedNote,
		FunctionInvocationQueued, FunctionInvocationRunning, fn).Scan(&dead, &open); err != nil {
		return 0, 0, fmt.Errorf("store: retry given up calls of %q: %w", fn, err)
	}
	if dead != expect {
		return 0, 0, ErrFunctionQueueChanged
	}
	room := dead
	if limit > 0 {
		room = min(dead, max(limit-open, 0))
	}
	res, err := tx.ExecContext(ctx, `UPDATE function_invocations SET status = ?, attempts = 0, next_attempt_at = ?, updated_at = ?
		WHERE id IN (SELECT id FROM function_invocations WHERE function = ? AND status = ? AND last_error NOT IN (?, ?) ORDER BY rowid LIMIT ?)`,
		FunctionInvocationQueued, fmtTS(now), fmtTS(now), fn, FunctionInvocationDead, FunctionDroppedNote, FunctionSkippedNote, room)
	if err != nil {
		return 0, 0, fmt.Errorf("store: retry given up calls of %q: %w", fn, err)
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("store: retry given up calls of %q: %w", fn, err)
	}
	return int(n), dead - int(n), nil
}

// SummarizeFunctionQueue counts fn's calls; GivenUpRecent counts those given up since.
func (db *DB) SummarizeFunctionQueue(ctx context.Context, fn string, since time.Time) (FunctionQueueSummary, error) {
	var s FunctionQueueSummary
	var oldest, newest, note sql.NullString
	err := db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(status = 'queued'), 0), COALESCE(SUM(status = 'running'), 0),
			COALESCE(SUM(status = 'dead' AND updated_at >= ?), 0), COALESCE(SUM(status = 'dead'), 0),
			COALESCE(SUM(status = 'dead' AND last_error NOT IN (?, ?)), 0),
			MIN(CASE WHEN status = 'queued' THEN created_at END),
			(SELECT id FROM function_invocations WHERE function = ? AND status = 'queued' ORDER BY rowid DESC LIMIT 1),
			(SELECT last_error FROM function_invocations WHERE function = ? AND status = 'dead' ORDER BY updated_at DESC LIMIT 1)
		FROM function_invocations WHERE function = ?
	`, fmtTS(since), FunctionDroppedNote, FunctionSkippedNote, fn, fn, fn).Scan(&s.Waiting, &s.Running, &s.GivenUpRecent, &s.GivenUp, &s.Retryable, &oldest, &newest, &note)
	if err != nil {
		return FunctionQueueSummary{}, fmt.Errorf("store: summarize function queue %q: %w", fn, err)
	}
	if oldest.Valid {
		s.OldestWaiting = parseTS(oldest.String)
	}
	s.NewestWaiting, s.LastGiveUpNote = newest.String, note.String
	return s, nil
}
