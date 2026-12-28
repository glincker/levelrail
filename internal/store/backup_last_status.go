package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// lastStatus returns the status of the newest row the query finds, "" when there is none.
func (db *DB) lastStatus(ctx context.Context, what, query string, args ...any) (string, error) {
	// ref: 056ea37c3e00
	var status string
	err := db.QueryRowContext(ctx, query, args...).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: last backup status of %s: %w", what, err)
	}
	return status, nil
}

// LastDatabaseBackupStatus is how the newest dump attempt of a database ended.
func (db *DB) LastDatabaseBackupStatus(ctx context.Context, database string) (string, error) {
	return db.lastStatus(ctx, database, `SELECT status FROM backup_history WHERE database_name = ? AND resource_kind = 'database' ORDER BY started_at DESC LIMIT 1`, database)
}

// LastBaseBackupStatus is how the newest base backup attempt of a database ended.
func (db *DB) LastBaseBackupStatus(ctx context.Context, database string) (string, error) {
	return db.lastStatus(ctx, database, `SELECT status FROM base_backup_history WHERE database_name = ? ORDER BY started_at DESC LIMIT 1`, database)
}

// The volume queries spell resource_kind as a literal: a bound value cannot match the partial index.
const lastVolumeBackupStatusSQL = `SELECT status FROM backup_history WHERE resource_kind = 'volume' AND service_name = ? AND volume_name = ? AND instr(object_key, ?) = 0 ORDER BY started_at DESC LIMIT 1`

// LastVolumeBackupStatus is how the newest scheduled or manual backup of a volume ended.
func (db *DB) LastVolumeBackupStatus(ctx context.Context, serviceName, volumeName string) (string, error) {
	return db.lastStatus(ctx, serviceName+"/"+volumeName, lastVolumeBackupStatusSQL,
		serviceName, volumeName, ContinuousCopyMarker)
}

// LastComposeServiceBackupStatus is how the newest dump attempt of a compose service ended.
func (db *DB) LastComposeServiceBackupStatus(ctx context.Context, app, service string) (string, error) {
	return db.lastStatus(ctx, app+"/"+service, `SELECT status FROM compose_service_backup_runs WHERE app = ?1 AND service = ?2 AND instance_id = `+composeInstanceSQL("?1", "?2")+` ORDER BY started_at DESC LIMIT 1`, app, service)
}
