package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Verdicts and checksum states recorded for one restore run.
const (
	RestoreVerdictPass       = "pass"
	RestoreVerdictFail       = "fail"
	RestoreChecksumMatched   = "matched"
	RestoreChecksumMismatch  = "mismatch"
	RestoreChecksumUnchecked = "unchecked"
)

// ErrRestoreVerificationNotFound means the restore run has no verification row.
var ErrRestoreVerificationNotFound = errors.New("store: restore verification not found")

// RestoreVerification is the post-restore report. TableCount and RowEstimate
// are -1 when the engine has no probe.
type RestoreVerification struct {
	RestoreHistoryID string
	Verdict          string
	Reason           string
	ChecksumState    string
	TableCount       int64
	RowEstimate      int64
	DurationMS       int64
	CreatedAt        string
}

// SaveRestoreVerification stores the report, replacing an earlier one for the same run.
func (db *DB) SaveRestoreVerification(ctx context.Context, v RestoreVerification) error {
	// ref: a67388bb235a
	_, err := db.ExecContext(ctx, `
		INSERT INTO restore_verifications (restore_history_id, verdict, reason, checksum_state, table_count, row_estimate, duration_ms, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(restore_history_id) DO UPDATE SET verdict = excluded.verdict, reason = excluded.reason,
			checksum_state = excluded.checksum_state, table_count = excluded.table_count,
			row_estimate = excluded.row_estimate, duration_ms = excluded.duration_ms, created_at = excluded.created_at
	`, v.RestoreHistoryID, v.Verdict, v.Reason, v.ChecksumState, v.TableCount, v.RowEstimate, v.DurationMS, v.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: save restore verification %q: %w", v.RestoreHistoryID, err)
	}
	return nil
}

// GetRestoreVerification returns the report of one restore run of databaseName.
func (db *DB) GetRestoreVerification(ctx context.Context, databaseName, restoreID string) (RestoreVerification, error) {
	var v RestoreVerification
	err := db.reader().QueryRowContext(ctx, `
		SELECT v.restore_history_id, v.verdict, v.reason, v.checksum_state, v.table_count, v.row_estimate, v.duration_ms, v.created_at
		FROM restore_verifications v JOIN restore_history r ON r.id = v.restore_history_id
		WHERE r.id = ? AND r.database_name = ?
	`, restoreID, databaseName).Scan(&v.RestoreHistoryID, &v.Verdict, &v.Reason, &v.ChecksumState, &v.TableCount, &v.RowEstimate, &v.DurationMS, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RestoreVerification{}, ErrRestoreVerificationNotFound
	}
	if err != nil {
		return RestoreVerification{}, fmt.Errorf("store: get restore verification %q: %w", restoreID, err)
	}
	return v, nil
}

// GetRestoreVerificationByID returns a report by restore run id, for volume restores that have no database name.
func (db *DB) GetRestoreVerificationByID(ctx context.Context, restoreID string) (RestoreVerification, error) {
	var v RestoreVerification
	err := db.reader().QueryRowContext(ctx, `
		SELECT restore_history_id, verdict, reason, checksum_state, table_count, row_estimate, duration_ms, created_at
		FROM restore_verifications WHERE restore_history_id = ?
	`, restoreID).Scan(&v.RestoreHistoryID, &v.Verdict, &v.Reason, &v.ChecksumState, &v.TableCount, &v.RowEstimate, &v.DurationMS, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return RestoreVerification{}, ErrRestoreVerificationNotFound
	}
	if err != nil {
		return RestoreVerification{}, fmt.Errorf("store: get restore verification %q: %w", restoreID, err)
	}
	return v, nil
}
