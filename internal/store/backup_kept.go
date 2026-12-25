package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
)

// Why retention keeps a backup that its rule no longer wants.
const (
	// BackupKeptRestored is a backup a restore or clone was made from.
	BackupKeptRestored = "restored"
	// BackupKeptReferenced is a backup a restore point, a deploy snapshot or a database upgrade uses.
	BackupKeptReferenced = "referenced"
)

// Backups a restore or clone refers to. The restore record is kept, so the backup is too.
const restoredBackupIDs = `SELECT backup_history_id FROM restore_history
	UNION SELECT backup_history_id FROM volume_clone_restores
	UNION SELECT backup_history_id FROM clone_restores`

// Backups something else can still ask for. Each reference ends: a restore point with its row or its project, a
// deploy snapshot with its row or its app, an upgrade once it is over and a later one has its own good backup.
const referencedBackupIDs = `SELECT i.backup_history_id FROM project_restore_point_items i
		JOIN project_restore_points p ON p.id = i.point_id JOIN projects j ON j.id = p.project_id
	UNION SELECT backup_history_id FROM deploy_db_snapshots
		WHERE app IN (SELECT name FROM desired_services UNION SELECT name FROM service_instances)
	UNION SELECT u.backup_id FROM db_upgrade_runs u
		WHERE u.state NOT IN ('` + DBUpgradeStateSucceeded + `', '` + DBUpgradeStateReverted + `', '` + DBUpgradeStateFailed + `')
		OR NOT EXISTS (SELECT 1 FROM db_upgrade_runs n JOIN backup_history b ON b.id = n.backup_id AND b.status = '` + BackupStatusSucceeded + `'
			WHERE n.database_name = u.database_name AND (n.created_at, n.id) > (u.created_at, u.id))`

// backupKeptSQL is why the backup_history row aliased h must stay, "" when nothing needs it.
const backupKeptSQL = `CASE WHEN h.id IN (` + restoredBackupIDs + `) THEN '` + BackupKeptRestored + `'
	WHEN h.id IN (` + referencedBackupIDs + `) THEN '` + BackupKeptReferenced + `' ELSE '' END`

// KeptBackups returns why retention must keep each of ids, leaving out the ones nothing needs.
func (db *DB) KeptBackups(ctx context.Context, ids []string) (map[string]string, error) {
	// ref: 2a1792253c9a
	return keptBackups(ctx, db, ids)
}

func keptBackups(ctx context.Context, q queryer, ids []string) (map[string]string, error) {
	out := make(map[string]string)
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err := q.QueryContext(ctx, `SELECT h.id, `+backupKeptSQL+` FROM backup_history h WHERE h.id IN (`+marks+`)`, args...) //nolint:gosec // only placeholders are interpolated
	if err != nil {
		return nil, fmt.Errorf("store: read backups still needed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, why string
		if err := rows.Scan(&id, &why); err != nil {
			return nil, fmt.Errorf("store: scan backup still needed: %w", err)
		}
		if why != "" {
			out[id] = why
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read backups still needed: %w", err)
	}
	return out, nil
}

type staleBackup struct {
	id     string
	pruned PrunedBackup
}

// deleteStaleBackups removes the stale backups and returns the removed ones; a backup something still needs stays.
func deleteStaleBackups(ctx context.Context, tx *sql.Tx, stale []staleBackup) ([]PrunedBackup, error) {
	ids := make([]string, len(stale))
	for i, s := range stale {
		ids[i] = s.id
	}
	kept, err := keptBackups(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]PrunedBackup, 0, len(stale))
	for _, s := range stale {
		if kept[s.id] != "" {
			continue
		}
		if _, err := deleteBackupRow(ctx, tx, s.id); err != nil {
			return nil, fmt.Errorf("delete %q: %w", s.id, err)
		}
		out = append(out, s.pruned)
	}
	return out, nil
}

// deleteBackupRow removes one backup with its verification runs, which only describe that backup.
func deleteBackupRow(ctx context.Context, tx *sql.Tx, id string) (sql.Result, error) {
	if _, err := tx.ExecContext(ctx, `DELETE FROM backup_verification WHERE backup_history_id = ?`, id); err != nil {
		return nil, fmt.Errorf("delete verifications: %w", err)
	}
	return tx.ExecContext(ctx, `DELETE FROM backup_history WHERE id = ?`, id)
}

func logKeptBackups(resource string, kept int) {
	if kept > 0 {
		slog.Info("store: retention kept backups that are still needed", slog.String("resource", resource), slog.Int("kept", kept))
	}
}
