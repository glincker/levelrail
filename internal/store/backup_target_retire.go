package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// BackupTargetInUseError lists the live things that still use a target.
type BackupTargetInUseError struct {
	Blockers []string
}

func (e *BackupTargetInUseError) Error() string {
	return "store: backup target is in use by " + strings.Join(e.Blockers, "; ")
}

// RetireBackupTarget removes a target from every live view when nothing live
// uses it. History rows of deleted resources stay for audit and keep their
// target id, so they still render; bucket objects are never touched. It
// returns how many history rows were detached and how many failed attempts of
// deleted resources were pruned.
func (db *DB) RetireBackupTarget(ctx context.Context, id string) (RetireResult, error) {
	detached, pruned, err := db.retireBackupTarget(ctx, id)
	if err != nil {
		return RetireResult{}, err
	}
	return RetireResult{Detached: detached, Pruned: pruned}, nil
}

// RetireResult reports what a retire changed besides the target row.
type RetireResult struct {
	Detached int
	Pruned   int
}

func (db *DB) retireBackupTarget(ctx context.Context, id string) (int, int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("store: retire backup target %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM backup_targets WHERE id = ? AND deleted_at = ''`, id).Scan(&exists); err != nil {
		return 0, 0, fmt.Errorf("store: retire backup target %q: %w", id, err)
	}
	if exists == 0 {
		return 0, 0, ErrBackupTargetNotFound
	}

	// Failed attempts left no artifact, so they never pin a target.
	pr, err := tx.ExecContext(ctx, `
		DELETE FROM backup_history
		WHERE target_id = ? AND status = ?
		  AND NOT EXISTS (SELECT 1 FROM desired_databases d WHERE backup_history.resource_kind = 'database' AND d.name = backup_history.database_name)
		  AND NOT EXISTS (SELECT 1 FROM desired_services sv WHERE backup_history.resource_kind = 'volume' AND sv.name = backup_history.service_name)
		  AND NOT EXISTS (SELECT 1 FROM deploy_db_snapshots p WHERE p.backup_history_id = backup_history.id)
		  AND NOT EXISTS (SELECT 1 FROM restore_history r WHERE r.backup_history_id = backup_history.id)
		  AND NOT EXISTS (SELECT 1 FROM backup_verification v WHERE v.backup_history_id = backup_history.id)
		  AND NOT EXISTS (SELECT 1 FROM volume_clone_restores c WHERE c.backup_history_id = backup_history.id)
		  AND NOT EXISTS (SELECT 1 FROM clone_restores cr WHERE cr.backup_history_id = backup_history.id)`,
		id, BackupStatusFailed)
	if err != nil {
		return 0, 0, fmt.Errorf("store: prune failed backup history for target %q: %w", id, err)
	}
	pruned64, _ := pr.RowsAffected()
	pruned := int(pruned64)

	blockers, err := backupTargetBlockers(ctx, tx, id)
	if err != nil {
		return 0, 0, err
	}
	if len(blockers) > 0 {
		return 0, 0, &BackupTargetInUseError{Blockers: blockers}
	}

	var detached int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM backup_history WHERE target_id = ?`, id).Scan(&detached); err != nil {
		return 0, 0, fmt.Errorf("store: count detached history for target %q: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM storage_destination_options WHERE target_id = ?`, id); err != nil {
		return 0, 0, fmt.Errorf("store: retire backup target %q: %w", id, err)
	}
	// Only apps waiting for an undo can still have these; a predeploy setting stays so a restored app keeps refusing unsafe deploys.
	for _, table := range []string{"log_archive_policies", "build_cache_settings"} {
		//nolint:gosec // constant table names
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE target_id = ?`, id); err != nil {
			return 0, 0, fmt.Errorf("store: retire backup target %q: %s: %w", id, table, err)
		}
	}
	// With no history left the row can go entirely.
	if detached == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM backup_targets WHERE id = ?`, id); err != nil {
			return 0, 0, fmt.Errorf("store: delete backup target %q: %w", id, err)
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE backup_targets SET deleted_at = ? WHERE id = ?`, time.Now().UTC().Format(time.RFC3339), id); err != nil {
		return 0, 0, fmt.Errorf("store: retire backup target %q: %w", id, err)
	}
	// A retired target cannot come back, so its credentials go in the same
	// transaction: either both happen or neither does.
	if err := deleteServiceSecretsTx(ctx, tx, BackupTargetSecretsKey(id)); err != nil {
		return 0, 0, err
	}
	if err := forgetConnectionRef(ctx, tx, ConnectionRefBackupTarget+id); err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("store: retire backup target %q: %w", id, err)
	}
	return detached, pruned, nil
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

const composeRunsBlocker = "compose database backup runs of existing app"

// Remedy is what the user can do, since some blockers cannot be deleted.
func (e *BackupTargetInUseError) Remedy() string {
	out := "remove or delete those first (for backup history, delete the listed backups or the database itself)"
	if slices.ContainsFunc(e.Blockers, func(b string) bool { return strings.Contains(b, composeRunsBlocker) }) {
		out += "; compose database backup runs cannot be deleted by hand: they age out only while that service has an active backup schedule with retention on another target, so keep this target until then, or remove that service from its app"
	}
	return out
}

type targetCheck struct{ label, query string }

// These two hand the target's own key to an app, so they also block switching to a borrowed one.
var (
	appStorageCheck    = targetCheck{"app storage target", `SELECT name FROM desired_services WHERE storage_target_id = ?`}
	storageBucketCheck = targetCheck{"storage bucket", `SELECT name FROM storage_buckets WHERE target_id = ?`}
	logArchiveCheck    = targetCheck{"log archive policy", `SELECT CASE WHEN app_name = '' THEN 'global' ELSE app_name END FROM log_archive_policies WHERE target_id = ?` + notInUndoWindow("app_name")}
	buildCacheCheck    = targetCheck{"build cache", `SELECT app_name FROM build_cache_settings WHERE target_id = ?` + notInUndoWindow("app_name")}
)

// WAL ships to the target of the latest succeeded base backup, whatever the database points at now.
var walArchiveCheck = targetCheck{"WAL archive", `SELECT d.name FROM desired_databases d WHERE d.pitr_enabled = 1 AND (
	SELECT h.target_id FROM base_backup_history h
	WHERE h.database_name = d.name AND h.status = 'succeeded' AND (h.instance_id = '' OR h.instance_id = d.instance_id)
	ORDER BY h.started_at DESC LIMIT 1) = ?`}

// azureRefusedChecks find the features that refuse Azure Blob when they are configured.
var azureRefusedChecks = []targetCheck{
	{"base backup or point-in-time restore", `SELECT name FROM desired_databases
		WHERE (pitr_enabled = 1 OR base_backup_schedule <> '') AND COALESCE(NULLIF(base_backup_target_id, ''), backup_target_id) = ?`},
	walArchiveCheck,
	{"oplog capture", `SELECT name FROM desired_databases WHERE oplog_target_id = ?`},
	{"control plane DR backup", `SELECT 'settings' FROM control_plane_dr_settings WHERE target_id = ? OR escrow_target_id = ? OR copy_target_id = ?`},
}

// BackupTargetS3Users names everything that reaches the target over S3, which blocks moving it to other
// storage. toAzure adds the features that work with other kinds but not with Azure Blob.
func (db *DB) BackupTargetS3Users(ctx context.Context, id string, toAzure bool) ([]string, error) {
	checks := []targetCheck{
		appStorageCheck, storageBucketCheck, logArchiveCheck, buildCacheCheck,
		{"storage default", `SELECT data_class FROM storage_defaults WHERE target_id = ? AND data_class NOT IN ('backups', 'dumps')`},
		{"audit export", `SELECT name FROM export_destinations WHERE kind = 'audit_s3' AND json_extract(options, '$.storage_target_id') = ?`},
	}
	if toAzure {
		checks = append(checks, azureRefusedChecks...)
	}
	return runTargetChecks(ctx, db, id, checks)
}

// backupTargetBlockers names each live reference: schedules, policies,
// running work, and history that belongs to a resource that still exists.
func backupTargetBlockers(ctx context.Context, q queryer, id string) ([]string, error) {
	return runTargetChecks(ctx, q, id, []targetCheck{
		{"database backup schedule", `SELECT name FROM desired_databases WHERE backup_target_id = ?`},
		{"volume backup schedule", `SELECT service_name || '/' || volume_name FROM service_volume_backups WHERE backup_target_id = ?`},
		{"compose database backup schedule", `SELECT app || '/' || service FROM compose_service_backups WHERE backup_target_id = ?`},
		{"base backup schedule", `SELECT name FROM desired_databases WHERE base_backup_target_id = ?`},
		{"oplog capture", `SELECT name FROM desired_databases WHERE oplog_target_id = ?`},
		walArchiveCheck,
		{"base backups of a point-in-time database", `SELECT DISTINCT d.name FROM base_backup_history h JOIN desired_databases d ON d.name = h.database_name AND (h.instance_id = '' OR h.instance_id = d.instance_id) WHERE h.target_id = ? AND h.status = 'succeeded' AND d.pitr_enabled = 1`},
		appStorageCheck,
		logArchiveCheck,
		storageBucketCheck,
		{"control plane DR backup", `SELECT 'settings' FROM control_plane_dr_settings WHERE target_id = ? OR escrow_target_id = ?`},
		{"backup copy destination", `SELECT 'settings' FROM backup_copy_settings WHERE target_id = ?`},
		{"control plane standby copy", `SELECT 'settings' FROM runtime_settings WHERE key = 'cp_standby.target' AND value = ?`},
		{"queued backup copy", `SELECT backup_history_id FROM backup_copies WHERE target_id = ? AND status IN ('pending', 'copying')`},
		{"predeploy snapshot setting", `SELECT app FROM app_predeploy_snapshot_settings WHERE target_id = ?` + notInUndoWindow("app")},
		{"running base backup", `SELECT database_name FROM base_backup_history WHERE target_id = ? AND status = 'running'`},
		{"running backup drill", `SELECT backup_history_id FROM backup_drills WHERE target_id = ? AND status = 'running'`},
		buildCacheCheck,
		{"storage default", `SELECT data_class FROM storage_defaults WHERE target_id = ?`},
		{"running backup", `SELECT COALESCE(NULLIF(database_name, ''), service_name) FROM backup_history WHERE target_id = ? AND status = 'running'`},
		{"pending restore", `SELECT r.database_name FROM restore_history r JOIN backup_history h ON h.id = r.backup_history_id WHERE h.target_id = ? AND r.status = 'running'`},
		{"pending volume restore", `SELECT h.service_name FROM volume_clone_restores c JOIN backup_history h ON h.id = c.backup_history_id WHERE h.target_id = ? AND c.status = 'running'`},
		{"backup history of existing database", `SELECT DISTINCT h.database_name FROM backup_history h JOIN desired_databases d ON d.name = h.database_name WHERE h.target_id = ? AND h.resource_kind = 'database'`},
		{composeRunsBlocker, `SELECT DISTINCT r.app || '/' || r.service FROM compose_service_backup_runs r WHERE r.target_id = ? AND r.status IN ('succeeded', 'running') AND EXISTS (SELECT 1 FROM desired_services s WHERE s.app_id = r.app AND (s.name = r.app || '-' || r.service OR s.name = r.service))`},
		{"external database backup", `SELECT name FROM external_database_backups WHERE target_id = ?`},
		{"running external database backup", `SELECT name FROM external_database_backup_runs WHERE target_id = ? AND status = 'running'`},
		{"backup history of external database", `SELECT DISTINCT r.name FROM external_database_backup_runs r JOIN external_databases d ON d.name = r.name WHERE r.target_id = ? AND r.status = 'succeeded'`},
		{"backup history of existing app", `SELECT DISTINCT h.service_name FROM backup_history h JOIN desired_services s ON s.name = h.service_name WHERE h.target_id = ? AND h.resource_kind = 'volume'`},
	})
}

func runTargetChecks(ctx context.Context, q queryer, id string, checks []targetCheck) ([]string, error) {
	var out []string
	for _, c := range checks {
		args := make([]any, strings.Count(c.query, "?"))
		for i := range args {
			args[i] = id
		}
		rows, err := q.QueryContext(ctx, c.query, args...)
		if err != nil {
			return nil, fmt.Errorf("store: check %s for target %q: %w", c.label, id, err)
		}
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("store: scan %s for target %q: %w", c.label, id, err)
			}
			names = append(names, n)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, fmt.Errorf("store: check %s for target %q: %w", c.label, id, err)
		}
		if len(names) > 0 {
			out = append(out, fmt.Sprintf("%d %s (%s)", len(names), c.label, strings.Join(names, ", ")))
		}
	}
	return out, nil
}
