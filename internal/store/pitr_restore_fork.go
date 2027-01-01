package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Fork states of an in-place point-in-time restore. Promotion forks the WAL, and a fork that was
// rolled back still exists in the archive. Empty means the database never started on the new data.
const (
	PITRForkOpen   = "open"
	PITRForkKept   = "kept"
	PITRForkUndone = "undone"
)

// HoldPITRRestore records, before the data volume is wiped, that its contents may be incomplete and
// which volume has the data from before.
func (db *DB) HoldPITRRestore(ctx context.Context, id, dataVolume, safetyVolume string) error {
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

// UndoPITRFork stops the database before its previous data is put back. An attempt that never
// started on the new data left no fork and keeps its state.
func (db *DB) UndoPITRFork(ctx context.Context, id, databaseName, at string) error {
	return db.startOrStopPITRFork(ctx, databaseName, true, id, `
		UPDATE pitr_restore_history SET
			forked_at = CASE WHEN fork_state = ? THEN ? ELSE forked_at END,
			fork_state = CASE WHEN fork_state = ? THEN ? ELSE fork_state END
		WHERE id = ?`, PITRForkOpen, at, PITRForkOpen, PITRForkUndone, id)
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

// SettlePITRRestore ends the hold: the data volume is whole again. A fork still open was promoted.
func (db *DB) SettlePITRRestore(ctx context.Context, id, at string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE pitr_restore_history SET held_volume = '', safety_volume = '',
			forked_at = CASE WHEN fork_state = ? THEN ? ELSE forked_at END,
			fork_state = CASE WHEN fork_state = ? THEN ? ELSE fork_state END
		WHERE id = ?`, PITRForkOpen, at, PITRForkOpen, PITRForkKept, id)
	return pitrRowChanged(res, err, "settle", id)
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
