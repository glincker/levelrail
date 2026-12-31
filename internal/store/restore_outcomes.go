package store

import (
	"context"
	"fmt"
)

// Operations a RestoreOutcome can describe.
const (
	RestoreOpDatabase     = "restore"
	RestoreOpPITR         = "pitr_restore"
	RestoreOpDatabaseMove = "database_move"
	RestoreOpVolume       = "volume_restore"
	RestoreOpClone        = "clone"
	RestoreOpVolumeClone  = "volume_clone"
	RestoreOpAppMove      = "app_move"
	RestoreOpComposeMove  = "compose_move"
	RestoreOpComposeDB    = "compose_db_restore"
)

// RestoreOutcome is one finished restore or move. Resource is the database or app
// it ran for, Part the volume or compose service, Target what a restore-as-new created.
type RestoreOutcome struct {
	Op, ID, Resource, Part, Target, Status, Error, At string
}

// ListRestoreOutcomes returns every succeeded or failed restore and move; a
// running or canceled one says nothing yet. A reverted or rolled back move counts
// as failed. Drain moves are left to the drain's own report, and runs older than
// the database now holding the name belong to a deleted one.
func (db *DB) ListRestoreOutcomes(ctx context.Context) ([]RestoreOutcome, error) {
	// ref: 78d30a2131bb
	rows, err := db.QueryContext(ctx, `
		SELECT op, id, resource, part, target, status, error, at FROM (
			SELECT CASE WHEN resource_kind = ? THEN ? ELSE ? END AS op, id,
				CASE WHEN resource_kind = ? THEN service_name ELSE database_name END AS resource,
				volume_name AS part, '' AS target, `+runStatusColumn+` AS status, error,
				COALESCE(NULLIF(finished_at, ''), started_at) AS at,
				CASE WHEN resource_kind = ? THEN '' ELSE database_name END AS db_name, started_at AS started FROM restore_history
			UNION ALL
			SELECT ?, id, source_database_name, '', new_database_name, status, error,
				COALESCE(NULLIF(finished_at, ''), started_at), new_database_name, started_at FROM clone_restores
			UNION ALL
			SELECT ?, id, source_service_name, source_volume_name, new_volume_name, status, error,
				COALESCE(NULLIF(finished_at, ''), started_at), '', '' FROM volume_clone_restores
			UNION ALL
			SELECT ?, id, service_name, '', '', status, error,
				COALESCE(NULLIF(finished_at, ''), started_at), '', '' FROM app_volume_moves
			UNION ALL
			SELECT ?, updated_at, app_id, '', '',
				CASE status WHEN ? THEN ? WHEN ? THEN ? WHEN ? THEN ? ELSE status END, detail, updated_at, '', '' FROM compose_stack_moves
			UNION ALL
			SELECT ?, id, database_name, '', '', status, error,
				COALESCE(NULLIF(finished_at, ''), started_at), database_name, started_at FROM pitr_restore_history
			UNION ALL
			SELECT CASE kind WHEN ? THEN ? ELSE ? END, id, resource, '', '',
				CASE status WHEN ? THEN ? ELSE status END, error,
				COALESCE(NULLIF(finished_at, ''), updated_at), CASE kind WHEN ? THEN resource ELSE '' END, started_at
				FROM node_moves WHERE drain_id = ''
		) AS outcomes WHERE status IN (?, ?)
			AND NOT EXISTS (SELECT 1 FROM desired_databases AS d
				WHERE d.name = outcomes.db_name AND datetime(outcomes.started) < datetime(d.created_at))`,
		BackupResourceKindVolume, RestoreOpVolume, RestoreOpDatabase, BackupResourceKindVolume, BackupResourceKindVolume,
		RestoreOpClone, RestoreOpVolumeClone, RestoreOpAppMove, RestoreOpComposeMove,
		ComposeMoveDone, BackupStatusSucceeded, ComposeMoveReverted, BackupStatusFailed, ComposeMoveFailed, BackupStatusFailed,
		RestoreOpPITR, NodeMoveKindDatabase, RestoreOpDatabaseMove, RestoreOpAppMove,
		NodeMoveStatusRolledBack, BackupStatusFailed, NodeMoveKindDatabase,
		BackupStatusSucceeded, BackupStatusFailed)
	if err != nil {
		return nil, fmt.Errorf("store: list restore outcomes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RestoreOutcome
	for rows.Next() {
		var o RestoreOutcome
		if err := rows.Scan(&o.Op, &o.ID, &o.Resource, &o.Part, &o.Target, &o.Status, &o.Error, &o.At); err != nil {
			return nil, fmt.Errorf("store: scan restore outcome: %w", err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list restore outcomes: %w", err)
	}
	return out, nil
}
