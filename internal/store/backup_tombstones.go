package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// The reason column starts with this header when the destination is known: prefix, hex digest, newline.
const (
	tombstoneDestPrefix = "dest:"
	tombstoneDestEnd    = len(tombstoneDestPrefix) + 2*sha256.Size
)

// BackupTombstone is a stored backup object that still has to be deleted from its target.
type BackupTombstone struct {
	ID        int64
	TargetID  string
	ObjectKey string
	Reason    string
	Attempts  int
	CreatedAt string
	// Destination is the BackupDestinationID the delete was for, empty when it was not recorded.
	Destination string
}

// BackupDestinationID identifies the storage a target points at, so a changed target can be told apart.
func BackupDestinationID(endpoint, region, bucket string) string {
	sum := sha256.Sum256([]byte(endpoint + "\x00" + region + "\x00" + bucket))
	return hex.EncodeToString(sum[:])
}

func splitTombstoneReason(stored string) (destination, reason string) {
	if strings.HasPrefix(stored, tombstoneDestPrefix) && len(stored) > tombstoneDestEnd && stored[tombstoneDestEnd] == '\n' {
		return stored[len(tombstoneDestPrefix):tombstoneDestEnd], stored[tombstoneDestEnd+1:]
	}
	return "", stored
}

const backupTombstoneCols = `id, target_id, object_key, reason, attempts, created_at`

func scanBackupTombstone(s rowScanner) (BackupTombstone, error) {
	var t BackupTombstone
	var stored string
	if err := s.Scan(&t.ID, &t.TargetID, &t.ObjectKey, &stored, &t.Attempts, &t.CreatedAt); err != nil {
		return BackupTombstone{}, err
	}
	t.Destination, t.Reason = splitTombstoneReason(stored)
	return t, nil
}

// AddBackupTombstone records an object whose delete failed, with the BackupDestinationID the delete was
// sent to, or "" when it was never sent. A repeat for the same object updates the record.
func (db *DB) AddBackupTombstone(ctx context.Context, targetID, objectKey, destination, reason string) error {
	if destination != "" {
		reason = tombstoneDestPrefix + destination + "\n" + reason
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO backup_object_tombstones (target_id, object_key, reason, created_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT(target_id, object_key) DO UPDATE SET reason = excluded.reason`,
		targetID, objectKey, reason, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("store: add backup tombstone %q: %w", objectKey, err)
	}
	return nil
}

func (db *DB) queryBackupTombstones(ctx context.Context, tail string, args ...any) ([]BackupTombstone, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+backupTombstoneCols+` FROM backup_object_tombstones `+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list backup tombstones: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BackupTombstone
	for rows.Next() {
		t, err := scanBackupTombstone(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan backup tombstone: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list backup tombstones: %w", err)
	}
	return out, nil
}

// ListBackupTombstones returns up to limit pending tombstones with an id above afterID, oldest first.
func (db *DB) ListBackupTombstones(ctx context.Context, afterID int64, limit int) ([]BackupTombstone, error) {
	return db.queryBackupTombstones(ctx, `WHERE id > ? ORDER BY id LIMIT ?`, afterID, limit)
}

// ListBackupTombstonesForTarget returns the deletes still failing on one target, oldest first.
func (db *DB) ListBackupTombstonesForTarget(ctx context.Context, targetID string) ([]BackupTombstone, error) {
	return db.queryBackupTombstones(ctx, `WHERE target_id = ? ORDER BY id`, targetID)
}

// GetBackupTombstone returns the failed delete of one object on one target; false if there is none.
func (db *DB) GetBackupTombstone(ctx context.Context, targetID, objectKey string) (BackupTombstone, bool, error) {
	t, err := scanBackupTombstone(db.QueryRowContext(ctx,
		`SELECT `+backupTombstoneCols+` FROM backup_object_tombstones WHERE target_id = ? AND object_key = ?`, targetID, objectKey))
	if errors.Is(err, sql.ErrNoRows) {
		return BackupTombstone{}, false, nil
	}
	if err != nil {
		return BackupTombstone{}, false, fmt.Errorf("store: get backup tombstone %q: %w", objectKey, err)
	}
	return t, true, nil
}

// CountBackupTombstones returns how many objects are still waiting to be deleted.
func (db *DB) CountBackupTombstones(ctx context.Context) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM backup_object_tombstones`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count backup tombstones: %w", err)
	}
	return n, nil
}

// ResolveBackupTombstone removes a tombstone once its object is gone.
func (db *DB) ResolveBackupTombstone(ctx context.Context, id int64) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM backup_object_tombstones WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: resolve backup tombstone %d: %w", id, err)
	}
	return nil
}

// BumpBackupTombstone records a failed retry and keeps the destination the first failure was recorded with.
func (db *DB) BumpBackupTombstone(ctx context.Context, id int64, reason string) error {
	if _, err := db.ExecContext(ctx, `UPDATE backup_object_tombstones SET attempts = attempts + 1,
		reason = CASE WHEN substr(reason, 1, ?1) = ?2 AND substr(reason, ?3, 1) = char(10) THEN substr(reason, 1, ?3) || ?4 ELSE ?4 END
		WHERE id = ?5`, len(tombstoneDestPrefix), tombstoneDestPrefix, tombstoneDestEnd+1, reason, id); err != nil {
		return fmt.Errorf("store: bump backup tombstone %d: %w", id, err)
	}
	return nil
}
