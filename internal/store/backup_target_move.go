package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// ErrBackupTargetMoveStale means the schedules changed since the plan was shown.
var ErrBackupTargetMoveStale = errors.New("store: backup target move plan is out of date")

// BackupTargetStay is something that keeps using the old target after a move.
type BackupTargetStay struct {
	Kind  string   `json:"kind"`
	Count int      `json:"count"`
	Names []string `json:"names"`
}

// BackupTargetMovePlan lists what a move changes and what it leaves behind.
type BackupTargetMovePlan struct {
	Databases []string           `json:"databases"`
	Volumes   []string           `json:"volumes"`
	Compose   []string           `json:"compose"`
	External  []string           `json:"external_databases"`
	Stays     []BackupTargetStay `json:"stays"`
}

// Hash binds a confirmation to the schedules that were shown.
func (p BackupTargetMovePlan) Hash(from, to string) string {
	// ref: 3d436277984a
	raw, _ := json.Marshal([]any{from, to, p.Databases, p.Volumes, p.Compose, p.External})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Without its own base schedule, a point-in-time database takes base backups to the dump target, so it cannot move.
const movableDatabase = `backup_target_id = ? AND NOT (pitr_enabled = 1 AND base_backup_schedule = '')`

var moveStayChecks = []targetCheck{
	{"point-in-time database without its own base backup schedule", `SELECT name FROM desired_databases WHERE backup_target_id = ? AND pitr_enabled = 1 AND base_backup_schedule = ''`},
	{"base backup", `SELECT name FROM desired_databases WHERE (pitr_enabled = 1 OR base_backup_schedule <> '') AND COALESCE(NULLIF(base_backup_target_id, ''), backup_target_id) = ?`},
	walArchiveCheck,
	{"oplog capture", `SELECT name FROM desired_databases WHERE oplog_target_id = ?`},
	appStorageCheck,
	storageBucketCheck,
	logArchiveCheck,
	buildCacheCheck,
	{"control plane DR backup", `SELECT 'settings' FROM control_plane_dr_settings WHERE target_id = ? OR escrow_target_id = ? OR copy_target_id = ?`},
	{"backup copy destination", `SELECT 'settings' FROM backup_copy_settings WHERE target_id = ?`},
	{"control plane standby copy", `SELECT 'settings' FROM runtime_settings WHERE key = 'cp_standby.target' AND value = ?`},
	{"predeploy snapshot setting", `SELECT app FROM app_predeploy_snapshot_settings WHERE target_id = ?`},
	{"storage default", `SELECT data_class FROM storage_defaults WHERE target_id = ?`},
	{"existing backup copy", `SELECT COALESCE(NULLIF(database_name, ''), service_name || '/' || volume_name) FROM backup_history WHERE target_id = ? AND status = 'succeeded'`},
	{"existing compose backup copy", `SELECT app || '/' || service FROM compose_service_backup_runs WHERE target_id = ? AND status = 'succeeded'`},
	{"existing external database backup copy", `SELECT name FROM external_database_backup_runs WHERE target_id = ? AND status = 'succeeded'`},
	{"existing base backup copy", `SELECT database_name FROM base_backup_history WHERE target_id = ? AND status = 'succeeded'`},
}

// PlanBackupTargetMove reports what moving from's schedules to another target would do.
func (db *DB) PlanBackupTargetMove(ctx context.Context, from, to string) (BackupTargetMovePlan, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return BackupTargetMovePlan{}, fmt.Errorf("store: plan backup target move: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockMoveTargets(ctx, tx, from, to); err != nil {
		return BackupTargetMovePlan{}, err
	}
	return planBackupTargetMove(ctx, tx, from)
}

// MoveBackupTarget repoints database, volume, compose and external database schedules in one transaction.
// It changes nothing unless planHash still matches.
func (db *DB) MoveBackupTarget(ctx context.Context, from, to, planHash string) (BackupTargetMovePlan, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return BackupTargetMovePlan{}, fmt.Errorf("store: move backup target %q: %w", from, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockMoveTargets(ctx, tx, from, to); err != nil {
		return BackupTargetMovePlan{}, err
	}
	plan, err := planBackupTargetMove(ctx, tx, from)
	if err != nil {
		return BackupTargetMovePlan{}, err
	}
	if plan.Hash(from, to) != planHash {
		return BackupTargetMovePlan{}, ErrBackupTargetMoveStale
	}
	for _, q := range []struct {
		query string
		args  []any
	}{
		// Base backups that followed the dump target are pinned so they stay.
		{`UPDATE desired_databases SET base_backup_target_id = ? WHERE base_backup_target_id = '' AND base_backup_schedule <> '' AND backup_target_id = ?`, []any{from, from}},
		{`UPDATE desired_databases SET backup_target_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE ` + movableDatabase, []any{to, from}},
		{`UPDATE service_volume_backups SET backup_target_id = ? WHERE backup_target_id = ?`, []any{to, from}},
		{`UPDATE compose_service_backups SET backup_target_id = ? WHERE backup_target_id = ?`, []any{to, from}},
		{`UPDATE external_database_backups SET target_id = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE target_id = ?`, []any{to, from}},
	} {
		if _, err := tx.ExecContext(ctx, q.query, q.args...); err != nil {
			return BackupTargetMovePlan{}, fmt.Errorf("store: move backup target %q: %w", from, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return BackupTargetMovePlan{}, fmt.Errorf("store: move backup target %q: %w", from, err)
	}
	db.noteChange(ChangeBackups)
	return plan, nil
}

// The write comes first, so nothing can attach or retire a target before the commit.
func lockMoveTargets(ctx context.Context, tx *sql.Tx, from, to string) error {
	res, err := tx.ExecContext(ctx, `UPDATE backup_targets SET deleted_at = '' WHERE id IN (?, ?) AND deleted_at = ''`, from, to)
	if err != nil {
		return fmt.Errorf("store: lock backup targets: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 2 {
		return errors.Join(ErrBackupTargetNotFound, err)
	}
	return nil
}

func planBackupTargetMove(ctx context.Context, q queryer, from string) (BackupTargetMovePlan, error) {
	plan := BackupTargetMovePlan{Stays: []BackupTargetStay{}}
	for _, m := range []struct {
		into  *[]string
		query string
	}{
		{&plan.Databases, `SELECT name FROM desired_databases WHERE ` + movableDatabase},
		{&plan.Volumes, `SELECT service_name || '/' || volume_name FROM service_volume_backups WHERE backup_target_id = ?`},
		{&plan.Compose, `SELECT app || '/' || service FROM compose_service_backups WHERE backup_target_id = ?`},
		{&plan.External, `SELECT name FROM external_database_backups WHERE target_id = ?`},
	} {
		names, err := targetNames(ctx, q, from, m.query)
		if err != nil {
			return plan, err
		}
		*m.into = names
	}
	for _, c := range moveStayChecks {
		names, err := targetNames(ctx, q, from, c.query)
		if err != nil {
			return plan, fmt.Errorf("%s: %w", c.label, err)
		}
		if len(names) == 0 {
			continue
		}
		count := len(names)
		// Copies repeat a name once per run, so the list is compacted and the count is not.
		plan.Stays = append(plan.Stays, BackupTargetStay{Kind: c.label, Count: count, Names: slices.Compact(names)})
	}
	return plan, nil
}

// targetNames returns the sorted first column of query, with id bound to every placeholder.
func targetNames(ctx context.Context, q queryer, id, query string) ([]string, error) {
	var args []any
	for _, r := range query {
		if r == '?' {
			args = append(args, id)
		}
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: read users of backup target %q: %w", id, err)
	}
	defer func() { _ = rows.Close() }()
	names := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("store: scan user of backup target %q: %w", id, err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: read users of backup target %q: %w", id, err)
	}
	slices.Sort(names)
	return names, nil
}
