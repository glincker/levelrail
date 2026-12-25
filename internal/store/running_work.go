package store

import (
	"context"
	"fmt"
)

// Kinds of RunningWork.
const (
	RunningVolumeMove      = "volume_move"
	RunningRestore         = "restore"
	RunningClone           = "clone"
	RunningBackup          = "backup"
	RunningDataImport      = "data_import"
	RunningDatabaseUpgrade = "database_upgrade"
	RunningServerMove      = "server_move"
)

// RunningWork is one row that says work is in progress.
type RunningWork struct {
	Kind, ID string
	// App or Database names what is worked on; exactly one is set.
	App, Database string
	StartedAt     string
	// SettledAtBoot is set when a restart ends a row left running, so it always belongs to this process.
	SettledAtBoot bool
	// Resumes is set for work that goes on after a restart.
	Resumes bool
}

// ListRunningWork returns every move, restore, clone, backup and import marked in progress. A row can be left over
// from a crash, so the caller decides which ones are still true.
func (db *DB) ListRunningWork(ctx context.Context) ([]RunningWork, error) {
	// ref: 432a5bf0962a
	rows, err := db.QueryContext(ctx, `
		SELECT ?, id, service_name, '', started_at, 1, 0 FROM app_volume_moves WHERE status = 'running'
		UNION ALL SELECT ?, id, CASE WHEN resource_kind = ? THEN service_name ELSE '' END,
		  CASE WHEN resource_kind = ? THEN '' ELSE database_name END, started_at, 1, 0 FROM restore_history WHERE status = 'running'
		UNION ALL SELECT ?, id, '', database_name, started_at, 0, 0 FROM pitr_restore_history WHERE status = 'running'
		UNION ALL SELECT ?, id, '', source_database_name, started_at, 1, 0 FROM clone_restores WHERE status = 'running'
		UNION ALL SELECT ?, id, source_service_name, '', started_at, 1, 0 FROM volume_clone_restores WHERE status = 'running'
		UNION ALL SELECT ?, id, CASE WHEN resource_kind = ? THEN service_name ELSE '' END,
		  CASE WHEN resource_kind = ? THEN '' ELSE database_name END, started_at, 0, 0 FROM backup_history WHERE status = 'running'
		UNION ALL SELECT ?, id, app, '', started_at, 1, 0 FROM compose_service_backup_runs WHERE status = 'running'
		UNION ALL SELECT ?, id, '', database_name, started_at, 0, 0 FROM base_backup_history WHERE status = 'running'
		UNION ALL SELECT ?, database_name, '', database_name, started_at, 0, 0 FROM database_data_imports WHERE status = ?
		UNION ALL SELECT ?, id, '', database_name, started_at, 0, 0 FROM database_major_upgrades WHERE status = 'running'
		UNION ALL SELECT ?, id, CASE WHEN kind = ? THEN '' ELSE resource END,
		  CASE WHEN kind = ? THEN resource ELSE '' END, started_at, 0, 1 FROM node_moves WHERE status = ?`,
		RunningVolumeMove,
		RunningRestore, BackupResourceKindVolume, BackupResourceKindVolume,
		RunningRestore,
		RunningClone,
		RunningClone,
		RunningBackup, BackupResourceKindVolume, BackupResourceKindVolume,
		RunningBackup,
		RunningBackup,
		RunningDataImport, DataImportCopying,
		RunningDatabaseUpgrade,
		RunningServerMove, NodeMoveKindDatabase, NodeMoveKindDatabase, NodeMoveStatusRunning)
	if err != nil {
		return nil, fmt.Errorf("store: list running work: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RunningWork
	for rows.Next() {
		var w RunningWork
		if err := rows.Scan(&w.Kind, &w.ID, &w.App, &w.Database, &w.StartedAt, &w.SettledAtBoot, &w.Resumes); err != nil {
			return nil, fmt.Errorf("store: scan running work: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate running work: %w", err)
	}
	return out, nil
}
