package store

import (
	"context"
	"fmt"
)

// Kinds of a recorded backup object.
const (
	BackupObjectDatabase = "database"
	BackupObjectVolume   = "volume"
	BackupObjectCompose  = "compose"
	BackupObjectBase     = "base_backup"
	BackupObjectCopy     = "copy"
)

// BackupObjectRow is one object a backup record points at.
type BackupObjectRow struct {
	HistoryID string
	TargetID  string
	Key       string
	Kind      string
	Resource  string
	Status    string
	SizeBytes int64
	StartedAt string
	Pinned    bool
	// KeptFor is why retention keeps the backup anyway, one of the BackupKept values or "".
	KeptFor string
	// Empty marks a volume backup that held no files.
	Empty bool
	// EarlierOwner marks a backup of an earlier app or database of this name, which retention leaves alone.
	EarlierOwner bool
}

var backupObjectRowsQuery = `
SELECT h.id, h.target_id, h.object_key,
	CASE WHEN h.resource_kind = 'volume' THEN 'volume' ELSE 'database' END,
	CASE WHEN h.resource_kind = 'volume' THEN h.service_name || '/' || h.volume_name ELSE h.database_name END,
	h.status, h.size_bytes, h.started_at,
	EXISTS (SELECT 1 FROM backup_pins p WHERE p.history_id = h.id),
	` + backupKeptSQL + `, h.empty,
	CASE WHEN h.resource_kind = 'volume'
		THEN h.instance_id != COALESCE((SELECT instance_id FROM service_instances WHERE name = h.service_name), '-')
		ELSE NOT COALESCE((SELECT (h.instance_id != '' AND h.instance_id = d.instance_id) OR (h.instance_id = '' AND h.started_at >= d.created_at)
			FROM desired_databases d WHERE d.name = h.database_name), 0) END
FROM backup_history h WHERE h.object_key != ''
UNION ALL
SELECT id, target_id, object_key, 'base_backup', database_name, status, size_bytes, started_at, 0, '', 0, 0
FROM base_backup_history WHERE object_key != ''
UNION ALL
SELECT id, target_id, object_key, 'compose', app || '/' || service, status, size_bytes, started_at, 0, '', 0,
	instance_id != ` + composeInstanceSQL("r.app", "r.service") + `
FROM compose_service_backup_runs r WHERE object_key != ''
UNION ALL
SELECT id, target_id, object_key, 'database', name, status, size_bytes, started_at, 0, '', 0, 0
FROM external_database_backup_runs WHERE object_key != ''
UNION ALL
SELECT h.id, c.target_id, h.object_key, 'copy',
	CASE WHEN h.resource_kind = 'volume' THEN h.service_name || '/' || h.volume_name ELSE h.database_name END,
	c.status, c.size_bytes, h.started_at, 0, '', 0, 0
FROM backup_copies c JOIN backup_history h ON h.id = c.backup_history_id WHERE h.object_key != ''`

// ListBackupObjectRows returns every object any backup record points at, on every target.
func (db *DB) ListBackupObjectRows(ctx context.Context) ([]BackupObjectRow, error) {
	// ref: e14e0d05d557
	rows, err := db.reader().QueryContext(ctx, backupObjectRowsQuery)
	if err != nil {
		return nil, fmt.Errorf("store: list backup object rows: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []BackupObjectRow
	for rows.Next() {
		var r BackupObjectRow
		if err := rows.Scan(&r.HistoryID, &r.TargetID, &r.Key, &r.Kind, &r.Resource, &r.Status, &r.SizeBytes, &r.StartedAt, &r.Pinned, &r.KeptFor, &r.Empty, &r.EarlierOwner); err != nil {
			return nil, fmt.Errorf("store: scan backup object row: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list backup object rows: %w", err)
	}
	return out, nil
}

// BackupKeyReferenced reads, fresh from the writer connection, whether any record on any target points at key.
func (db *DB) BackupKeyReferenced(ctx context.Context, key string) (bool, error) {
	var referenced bool
	err := db.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM backup_history WHERE object_key = ?1)
		OR EXISTS (SELECT 1 FROM base_backup_history WHERE object_key = ?1)
		OR EXISTS (SELECT 1 FROM compose_service_backup_runs WHERE object_key = ?1)
		OR EXISTS (SELECT 1 FROM external_database_backup_runs WHERE object_key = ?1)`, key).Scan(&referenced)
	if err != nil {
		return false, fmt.Errorf("store: records of backup object %q: %w", key, err)
	}
	return referenced, nil
}
