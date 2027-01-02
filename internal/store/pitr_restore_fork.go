package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Fork states of an in-place point-in-time restore. Promotion forks the WAL, and a fork that was
// rolled back still exists in the archive. Empty means the database never started on the new data.
const (
	PITRForkOpen = "open"
	// PITRForkStopping is a fork being stopped by recovery: it may still promote until the database is gone.
	PITRForkStopping = "stopping"
	PITRForkKept     = "kept"
	PITRForkUndone   = "undone"
)

// HoldPITRRestore records, before the data volume is wiped, that its contents may be incomplete and
// which volume has the data from before.
func (db *DB) HoldPITRRestore(ctx context.Context, id, dataVolume, safetyVolume string) error {
	// ref: d8f867ef30df
	res, err := db.ExecContext(ctx, `UPDATE pitr_restore_history SET held_volume = ?, safety_volume = ?
		WHERE id = ? AND EXISTS (SELECT 1 FROM desired_databases d WHERE d.name = database_name)`, dataVolume, safetyVolume, id)
	return pitrRowChanged(res, err, "hold", id)
}

// OpenPITRFork starts the database on the restored data. The mark and the start are one write, so a
// promotion can never happen without it.
func (db *DB) OpenPITRFork(ctx context.Context, id, databaseName, at string) error {
	return db.startOrStopPITRFork(ctx, databaseName, false, id,
		`UPDATE pitr_restore_history SET fork_state = ?, forked_at = ? WHERE id = ?`, PITRForkOpen, at, id)
}

// StopPITRFork stops a database on an open fork without deciding yet whether it took writes.
func (db *DB) StopPITRFork(ctx context.Context, id, databaseName string) error {
	return db.startOrStopPITRFork(ctx, databaseName, true, id,
		`UPDATE pitr_restore_history SET fork_state = ? WHERE id = ?`, PITRForkStopping, id)
}

// UndoPITRFork stops the database before its previous data is put back. An attempt that never
// started on the new data left no fork and keeps its state.
func (db *DB) UndoPITRFork(ctx context.Context, id, databaseName, at string) error {
	return db.startOrStopPITRFork(ctx, databaseName, true, id, `
		UPDATE pitr_restore_history SET
			forked_at = CASE WHEN fork_state IN (?, ?) THEN ? ELSE forked_at END,
			fork_state = CASE WHEN fork_state IN (?, ?) THEN ? ELSE fork_state END
		WHERE id = ?`, PITRForkOpen, PITRForkStopping, at, PITRForkOpen, PITRForkStopping, PITRForkUndone, id)
}

func (db *DB) startOrStopPITRFork(ctx context.Context, databaseName string, suspended bool, id, query string, args ...any) error {
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: mark pitr restore %q: begin: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, query, args...)
	if err := pitrRowChanged(res, err, "mark", id); err != nil {
		return err
	}
	if err := setDatabaseSuspended(ctx, tx, databaseName, suspended); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: mark pitr restore %q: commit: %w", id, err)
	}
	passed()
	return nil
}

// SettlePITRRestore ends the hold: the data volume is whole again. A fork still open was promoted,
// so it keeps the time it opened: settling may happen long after.
func (db *DB) SettlePITRRestore(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE pitr_restore_history SET held_volume = '', safety_volume = '',
			fork_state = CASE WHEN fork_state = ? THEN ? ELSE fork_state END
		WHERE id = ?`, PITRForkOpen, PITRForkKept, id)
	return pitrRowChanged(res, err, "settle", id)
}

// FinishHeldPITRRestore ends the hold, records the outcome and, with resume, starts the database in one write:
// a partial one would either drop the restore from the held list or let a retry overwrite a running database.
func (db *DB) FinishHeldPITRRestore(ctx context.Context, id, databaseName string, resume bool, status, errMsg, finishedAt string) error {
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: finish held pitr restore %q: begin: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `
		UPDATE pitr_restore_history SET held_volume = '', safety_volume = '',
			fork_state = CASE WHEN fork_state = ? THEN ? ELSE fork_state END,
			status = ?, error = ?, finished_at = ?
		WHERE id = ?`, PITRForkOpen, PITRForkKept, status, errMsg, finishedAt, id)
	if err := pitrRowChanged(res, err, "finish held", id); err != nil {
		return err
	}
	if resume {
		if err := setDatabaseSuspended(ctx, tx, databaseName, false); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: finish held pitr restore %q: commit: %w", id, err)
	}
	passed()
	return nil
}

// databaseDataHeld is true while a restore may have left the data volume incomplete. With an open fork
// the volume was whole and the database ran on it. It takes the database name once.
const databaseDataHeld = `EXISTS (SELECT 1 FROM pitr_restore_history WHERE database_name = ? AND held_volume <> '' AND fork_state <> '` + PITRForkOpen + `')`

// DatabaseRestoreHeldError names the volume that still has the data from before the restore.
type DatabaseRestoreHeldError struct{ SafetyVolume string }

func (e *DatabaseRestoreHeldError) Error() string {
	return fmt.Sprintf("a point-in-time restore of this database was interrupted, so its data may be incomplete. The data from before the restore is safe in volume %q. Restart Levelrail to put it back", e.SafetyVolume)
}

func (e *DatabaseRestoreHeldError) Unwrap() error { return ErrDatabaseRestoreHeld }

func (db *DB) databaseHoldError(ctx context.Context, name string) error {
	held, err := db.listHeldPITRRestores(ctx, `database_name = ? AND fork_state <> ?`, name, PITRForkOpen)
	if err != nil || len(held) == 0 {
		return err
	}
	return &DatabaseRestoreHeldError{SafetyVolume: held[0].SafetyVolume}
}

// ListHeldPITRRestores returns every in-place restore whose data volume is not settled, whatever its status.
func (db *DB) ListHeldPITRRestores(ctx context.Context) ([]PITRRestoreHistory, error) {
	return db.listHeldPITRRestores(ctx, `1 = 1`)
}

func (db *DB) listHeldPITRRestores(ctx context.Context, where string, args ...any) ([]PITRRestoreHistory, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+pitrRestoreColumns+` FROM pitr_restore_history WHERE held_volume <> '' AND `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list held pitr restores: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PITRRestoreHistory
	for rows.Next() {
		h, err := scanPITRRestore(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan held pitr restore: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate held pitr restores: %w", err)
	}
	return out, nil
}

func pitrRowChanged(res sql.Result, err error, what, id string) error {
	if err != nil {
		return fmt.Errorf("store: %s pitr restore %q: %w", what, id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: %s pitr restore %q: %w", what, id, err)
	}
	if n == 0 {
		return ErrPITRRestoreHistoryNotFound
	}
	return nil
}
