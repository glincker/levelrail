package store

import (
	"context"
	"fmt"
	"strings"
)

// BackupDatabaseContent is one logical database inside a SQL engine backup.
type BackupDatabaseContent struct {
	Database string
	Main     bool
	Bytes    int64
	Logins   int
	Checksum string
}

// SetBackupContents records what a backup holds, replacing any earlier rows.
func (db *DB) SetBackupContents(ctx context.Context, backupHistoryID string, contents []BackupDatabaseContent) error {
	// ref: c25344fc48c4
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set backup contents %q: %w", backupHistoryID, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM backup_contents WHERE backup_history_id = ?`, backupHistoryID); err != nil {
		return fmt.Errorf("store: clear backup contents %q: %w", backupHistoryID, err)
	}
	for _, c := range contents {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO backup_contents (backup_history_id, database_name, is_main, bytes, logins, checksum_sha256)
			VALUES (?, ?, ?, ?, ?, ?)
		`, backupHistoryID, c.Database, c.Main, c.Bytes, c.Logins, c.Checksum); err != nil {
			return fmt.Errorf("store: set backup contents %q: %w", backupHistoryID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set backup contents %q: %w", backupHistoryID, err)
	}
	return nil
}

// BackupContents returns the recorded contents per backup id, main database
// first. An id without rows is absent from the map.
func (db *DB) BackupContents(ctx context.Context, ids []string) (map[string][]BackupDatabaseContent, error) {
	out := map[string][]BackupDatabaseContent{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := db.QueryContext(ctx, `SELECT backup_history_id, database_name, is_main, bytes, logins, checksum_sha256
		FROM backup_contents WHERE backup_history_id IN (?`+strings.Repeat(",?", len(ids)-1)+`)
		ORDER BY backup_history_id, is_main DESC, database_name`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list backup contents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id string
		var c BackupDatabaseContent
		if err := rows.Scan(&id, &c.Database, &c.Main, &c.Bytes, &c.Logins, &c.Checksum); err != nil {
			return nil, fmt.Errorf("store: scan backup contents: %w", err)
		}
		out[id] = append(out[id], c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list backup contents: %w", err)
	}
	return out, nil
}
