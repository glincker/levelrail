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
	RestoreKindDatabase      = "database"
	RestoreKindVolume        = "volume"
)

// ErrRestoreVerificationNotFound means the restore run has no verification row.
var ErrRestoreVerificationNotFound = errors.New("store: restore verification not found")

// RestoreVerification is the post-restore report. TableCount and RowEstimate
// are -1 when the engine has no probe. Volume reports use FileCount and
// TotalBytes (-1 when not inspected) and leave the database probe fields at -1.
type RestoreVerification struct {
	RestoreHistoryID string
	Verdict          string
	Reason           string
	ChecksumState    string
	TableCount       int64
	RowEstimate      int64
	DurationMS       int64
	CreatedAt        string
	Kind             string
	FileCount        int64
	TotalBytes       int64
	NotInspected     bool
}

const restoreVerificationColumns = `restore_history_id, verdict, reason, checksum_state, table_count, row_estimate, duration_ms, created_at, kind, file_count, total_bytes, not_inspected`

func scanRestoreVerification(row rowScanner) (RestoreVerification, error) {
	var v RestoreVerification
	var notInspected int64
	err := row.Scan(&v.RestoreHistoryID, &v.Verdict, &v.Reason, &v.ChecksumState, &v.TableCount, &v.RowEstimate, &v.DurationMS, &v.CreatedAt, &v.Kind, &v.FileCount, &v.TotalBytes, &notInspected)
	v.NotInspected = notInspected != 0
	return v, err
}

// SaveRestoreVerification stores the report, replacing an earlier one for the same run.
func (db *DB) SaveRestoreVerification(ctx context.Context, v RestoreVerification) error {
	// ref: a67388bb235a
	kind := v.Kind
	if kind == "" {
		kind = RestoreKindDatabase
	}
	if kind == RestoreKindDatabase {
		// A database report has no file figures; store the same -1 sentinel the probe columns use.
		v.FileCount, v.TotalBytes = -1, -1
	}
	notInspected := 0
	if v.NotInspected {
		notInspected = 1
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO restore_verifications (restore_history_id, verdict, reason, checksum_state, table_count, row_estimate, duration_ms, created_at, kind, file_count, total_bytes, not_inspected)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(restore_history_id) DO UPDATE SET verdict = excluded.verdict, reason = excluded.reason,
			checksum_state = excluded.checksum_state, table_count = excluded.table_count,
			row_estimate = excluded.row_estimate, duration_ms = excluded.duration_ms, created_at = excluded.created_at,
			kind = excluded.kind, file_count = excluded.file_count, total_bytes = excluded.total_bytes, not_inspected = excluded.not_inspected
	`, v.RestoreHistoryID, v.Verdict, v.Reason, v.ChecksumState, v.TableCount, v.RowEstimate, v.DurationMS, v.CreatedAt, kind, v.FileCount, v.TotalBytes, notInspected)
	if err != nil {
		return fmt.Errorf("store: save restore verification %q: %w", v.RestoreHistoryID, err)
	}
	return nil
}

// GetRestoreVerification returns the report of one restore run of databaseName.
func (db *DB) GetRestoreVerification(ctx context.Context, databaseName, restoreID string) (RestoreVerification, error) {
	v, err := scanRestoreVerification(db.reader().QueryRowContext(ctx, `
		SELECT v.restore_history_id, v.verdict, v.reason, v.checksum_state, v.table_count, v.row_estimate, v.duration_ms, v.created_at, v.kind, v.file_count, v.total_bytes, v.not_inspected
		FROM restore_verifications v JOIN restore_history r ON r.id = v.restore_history_id
		WHERE r.id = ? AND r.database_name = ?
	`, restoreID, databaseName))
	if errors.Is(err, sql.ErrNoRows) {
		return RestoreVerification{}, ErrRestoreVerificationNotFound
	}
	if err != nil {
		return RestoreVerification{}, fmt.Errorf("store: get restore verification %q: %w", restoreID, err)
	}
	return v, nil
}

// GetVolumeRestoreVerification returns the report of one restore run of an app volume, scoped so a run id of another volume is not found.
func (db *DB) GetVolumeRestoreVerification(ctx context.Context, serviceName, volumeName, restoreID string) (RestoreVerification, error) {
	v, err := scanRestoreVerification(db.reader().QueryRowContext(ctx, `
		SELECT v.restore_history_id, v.verdict, v.reason, v.checksum_state, v.table_count, v.row_estimate, v.duration_ms, v.created_at, v.kind, v.file_count, v.total_bytes, v.not_inspected
		FROM restore_verifications v JOIN restore_history r ON r.id = v.restore_history_id
		WHERE r.id = ? AND r.resource_kind = ? AND r.service_name = ? AND r.volume_name = ?
	`, restoreID, BackupResourceKindVolume, serviceName, volumeName))
	if errors.Is(err, sql.ErrNoRows) {
		return RestoreVerification{}, ErrRestoreVerificationNotFound
	}
	if err != nil {
		return RestoreVerification{}, fmt.Errorf("store: get volume restore verification %q: %w", restoreID, err)
	}
	return v, nil
}

// GetRestoreVerificationByID returns a report by restore run id, for callers that already checked the run's owner.
func (db *DB) GetRestoreVerificationByID(ctx context.Context, restoreID string) (RestoreVerification, error) {
	v, err := scanRestoreVerification(db.reader().QueryRowContext(ctx, `
		SELECT `+restoreVerificationColumns+` FROM restore_verifications WHERE restore_history_id = ?
	`, restoreID))
	if errors.Is(err, sql.ErrNoRows) {
		return RestoreVerification{}, ErrRestoreVerificationNotFound
	}
	if err != nil {
		return RestoreVerification{}, fmt.Errorf("store: get restore verification %q: %w", restoreID, err)
	}
	return v, nil
}
