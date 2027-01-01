package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrPITRRestoreHistoryNotFound is returned by FinishPITRRestoreHistory
// when id doesn't match any row.
var ErrPITRRestoreHistoryNotFound = errors.New("store: pitr restore history record not found")

// PITRRestoreHistory is one attempted point-in-time restore of one
// database, restore_history's PITR counterpart (see
// migrations/0115_database_pitr.sql's own comment for why this is a
// separate table rather than new columns on restore_history).
type PITRRestoreHistory struct {
	ID                  string
	DatabaseName        string
	BaseBackupHistoryID string
	TargetTimestamp     string
	Status              string
	Error               string
	StartedAt           string
	FinishedAt          string
	// ForkState, ForkedAt and the volumes are only set by an in-place PostgreSQL restore.
	ForkState    string
	ForkedAt     string
	HeldVolume   string
	SafetyVolume string
}

const pitrRestoreColumns = `id, database_name, base_backup_history_id, target_timestamp, status, error, started_at, finished_at,
			fork_state, forked_at, held_volume, safety_volume`

func scanPITRRestore(scan func(...any) error) (PITRRestoreHistory, error) {
	var h PITRRestoreHistory
	err := scan(&h.ID, &h.DatabaseName, &h.BaseBackupHistoryID, &h.TargetTimestamp, &h.Status, &h.Error, &h.StartedAt, &h.FinishedAt,
		&h.ForkState, &h.ForkedAt, &h.HeldVolume, &h.SafetyVolume)
	return h, err
}

// StartPITRRestoreHistory records a PITR restore attempt beginning,
// status BackupStatusRunning, the same "write running before any real
// work happens" discipline StartRestoreHistory's own doc comment
// explains.
func (db *DB) StartPITRRestoreHistory(ctx context.Context, h PITRRestoreHistory) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO pitr_restore_history (id, database_name, base_backup_history_id, target_timestamp, status, error, started_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, '')
	`, h.ID, h.DatabaseName, h.BaseBackupHistoryID, h.TargetTimestamp, BackupStatusRunning, h.Error, h.StartedAt)
	if err != nil {
		return fmt.Errorf("store: start pitr restore history %q: %w", h.ID, err)
	}
	return nil
}

// NotePITRRestoreHistory replaces the note on a still running attempt.
func (db *DB) NotePITRRestoreHistory(ctx context.Context, id, note string) error {
	if _, err := db.ExecContext(ctx, `UPDATE pitr_restore_history SET error = ? WHERE id = ? AND status = ?`, note, id, BackupStatusRunning); err != nil {
		return fmt.Errorf("store: note pitr restore history %q: %w", id, err)
	}
	return nil
}

// ListRunningPITRRestoreHistory returns every attempt still marked running.
func (db *DB) ListRunningPITRRestoreHistory(ctx context.Context) ([]PITRRestoreHistory, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, database_name, error FROM pitr_restore_history WHERE status = ?`, BackupStatusRunning)
	if err != nil {
		return nil, fmt.Errorf("store: list running pitr restore history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PITRRestoreHistory
	for rows.Next() {
		h := PITRRestoreHistory{Status: BackupStatusRunning}
		if err := rows.Scan(&h.ID, &h.DatabaseName, &h.Error); err != nil {
			return nil, fmt.Errorf("store: scan running pitr restore history: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate running pitr restore history: %w", err)
	}
	return out, nil
}

// FinishPITRRestoreHistory updates a running PITR restore history row to
// its final status.
func (db *DB) FinishPITRRestoreHistory(ctx context.Context, id, status, errMsg, finishedAt string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE pitr_restore_history
		SET status = ?, error = ?, finished_at = ?
		WHERE id = ?
	`, status, errMsg, finishedAt, id)
	if err != nil {
		return fmt.Errorf("store: finish pitr restore history %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: finish pitr restore history %q: %w", id, err)
	}
	if n == 0 {
		return ErrPITRRestoreHistoryNotFound
	}
	return nil
}

// ListPITRRestoreHistory returns every PITR restore attempt for
// databaseName, newest first, leaving out an earlier database's attempts.
func (db *DB) ListPITRRestoreHistory(ctx context.Context, databaseName string) ([]PITRRestoreHistory, error) {
	live, err := db.liveDatabase(ctx, databaseName)
	if err != nil {
		return nil, fmt.Errorf("store: list pitr restore history for %q: %w", databaseName, err)
	}
	var since time.Time
	if live != nil {
		since, _ = time.Parse(time.RFC3339, live.CreatedAt)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT `+pitrRestoreColumns+`
		FROM pitr_restore_history
		WHERE database_name = ?
		ORDER BY started_at DESC
	`, databaseName)
	if err != nil {
		return nil, fmt.Errorf("store: list pitr restore history for %q: %w", databaseName, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []PITRRestoreHistory
	for rows.Next() {
		h, err := scanPITRRestore(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan pitr restore history row: %w", err)
		}
		if at, perr := time.Parse(time.RFC3339, h.StartedAt); perr != nil || !at.Before(since.Truncate(time.Second)) {
			out = append(out, h)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate pitr restore history rows: %w", err)
	}
	return out, nil
}

// GetPITRRestoreHistory returns the PITR restore attempt with this ID,
// or ErrPITRRestoreHistoryNotFound.
func (db *DB) GetPITRRestoreHistory(ctx context.Context, id string) (PITRRestoreHistory, error) {
	h, err := scanPITRRestore(db.QueryRowContext(ctx, `
		SELECT `+pitrRestoreColumns+`
		FROM pitr_restore_history
		WHERE id = ?
	`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return PITRRestoreHistory{}, ErrPITRRestoreHistoryNotFound
	}
	if err != nil {
		return PITRRestoreHistory{}, fmt.Errorf("store: get pitr restore history %q: %w", id, err)
	}
	return h, nil
}
