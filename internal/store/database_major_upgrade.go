package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrMajorUpgradeNotFound is returned when an upgrade id matches no row.
var ErrMajorUpgradeNotFound = errors.New("store: database major upgrade not found")

// ErrDatabaseRestoreActive means a restore is still writing to the database.
var ErrDatabaseRestoreActive = errors.New("store: a restore of this database is still running")

// MajorUpgradeStatusRolledBack marks an upgrade undone by a rollback; the other
// statuses reuse the shared BackupStatus* values.
const MajorUpgradeStatusRolledBack = "rolled_back"

// MajorUpgrade is one guarded major version upgrade attempt of a database.
type MajorUpgrade struct {
	ID             string
	DatabaseName   string
	FromVersion    string
	ToVersion      string
	Status         string
	Phase          string
	SnapshotVolume string
	Error          string
	StartedAt      string
	FinishedAt     string
}

const majorUpgradeColumns = `id, database_name, from_version, to_version, status, phase, snapshot_volume, error, started_at, finished_at`

func majorUpgradeScanArgs(u *MajorUpgrade) []any {
	return []any{&u.ID, &u.DatabaseName, &u.FromVersion, &u.ToVersion, &u.Status, &u.Phase, &u.SnapshotVolume, &u.Error, &u.StartedAt, &u.FinishedAt}
}

// StartMajorUpgrade records an upgrade attempt as running.
func (db *DB) StartMajorUpgrade(ctx context.Context, u MajorUpgrade) error {
	res, err := db.ExecContext(ctx, `
		INSERT INTO database_major_upgrades (id, database_name, from_version, to_version, status, phase, started_at)
		SELECT ?, ?, ?, ?, ?, 'preflight', ? WHERE `+databaseNotMoving+` AND NOT `+dbUpgradeActive+` AND NOT `+databaseRestoreRunning+`
	`, u.ID, u.DatabaseName, u.FromVersion, u.ToVersion, BackupStatusRunning, u.StartedAt, u.DatabaseName, u.DatabaseName, u.DatabaseName, u.DatabaseName)
	if err != nil {
		return fmt.Errorf("store: start major upgrade %q: %w", u.ID, err)
	}
	return db.majorUpgradeRefusal(ctx, res, u.DatabaseName)
}

// majorUpgradeRefusal names why a guarded write changed nothing: a minor or patch upgrade in
// flight, whose revert would rewrite the same volume, a restore, or a move.
func (db *DB) majorUpgradeRefusal(ctx context.Context, res sql.Result, name string) error {
	refused := movingUnlessChanged(res)
	if !errors.Is(refused, ErrDatabaseMoving) {
		return refused
	}
	var active, restoring bool
	if err := db.QueryRowContext(ctx, `SELECT `+dbUpgradeActive+`, `+databaseRestoreRunning, name, name, name).Scan(&active, &restoring); err != nil {
		return fmt.Errorf("store: check upgrade and restore runs of %q: %w", name, err)
	}
	if active {
		return ErrDBUpgradeActive
	}
	if restoring {
		return ErrDatabaseRestoreActive
	}
	return refused
}

// databaseRestoreRunning also covers a cut off restore that is not settled. It takes the database name twice. An app volume restore leaves database_name empty.
const databaseRestoreRunning = `(EXISTS (SELECT 1 FROM restore_history WHERE database_name = ? AND status = '` + BackupStatusRunning + `')
	OR EXISTS (SELECT 1 FROM pitr_restore_history WHERE database_name = ? AND (status = '` + BackupStatusRunning + `' OR held_volume <> '')))`

// majorUpgradeRunning takes the database name as its one argument.
const majorUpgradeRunning = `EXISTS (SELECT 1 FROM database_major_upgrades WHERE database_name = ? AND status = '` + BackupStatusRunning + `')`

// databaseUpgradeOpen is any unfinished upgrade: major, minor or patch. It takes the database name twice.
const databaseUpgradeOpen = `(` + dbUpgradeActive + ` OR ` + majorUpgradeRunning + `)`

// databaseNotMoving is checked in the same statement as the upgrade write, so a move that is already
// recorded always wins and one recorded later sees the upgrade in its preflight.
const databaseNotMoving = `NOT EXISTS (SELECT 1 FROM node_moves WHERE kind = '` + NodeMoveKindDatabase + `' AND status = '` + NodeMoveStatusRunning + `' AND resource = ?)`

func movingUnlessChanged(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: upgrade rows affected: %w", err)
	}
	if n == 0 {
		return ErrDatabaseMoving
	}
	return nil
}

// ReopenMajorUpgradeForRollback marks a finished upgrade as running again while its snapshot is put
// back, so no move can start meanwhile and a restart resumes the rollback.
func (db *DB) ReopenMajorUpgradeForRollback(ctx context.Context, u MajorUpgrade) error {
	res, err := db.ExecContext(ctx, `UPDATE database_major_upgrades SET status = ?, phase = 'rollback' WHERE id = ? AND status <> ? AND `+databaseNotMoving+` AND NOT `+dbUpgradeActive+` AND NOT `+databaseRestoreRunning,
		BackupStatusRunning, u.ID, BackupStatusRunning, u.DatabaseName, u.DatabaseName, u.DatabaseName, u.DatabaseName)
	if err != nil {
		return fmt.Errorf("store: reopen major upgrade %q: %w", u.ID, err)
	}
	return db.majorUpgradeRefusal(ctx, res, u.DatabaseName)
}

// UpdateMajorUpgradePhase records the phase an upgrade reached and, once one
// exists, its rollback snapshot volume (empty keeps the stored value).
func (db *DB) UpdateMajorUpgradePhase(ctx context.Context, id, phase, snapshotVolume string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE database_major_upgrades
		SET phase = ?, snapshot_volume = CASE WHEN ? = '' THEN snapshot_volume ELSE ? END
		WHERE id = ?
	`, phase, snapshotVolume, snapshotVolume, id)
	return checkMajorUpgradeUpdate(res, err, id, "update phase")
}

// FinishMajorUpgrade stores an upgrade's final status. A settled one gets its handover phase in the
// same write, so no reader ever sees it finished in a phase that would be rolled back.
func (db *DB) FinishMajorUpgrade(ctx context.Context, id, status, errMsg, finishedAt string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE database_major_upgrades SET status = ?, error = ?, finished_at = ?,
			phase = CASE ? WHEN '`+BackupStatusSucceeded+`' THEN 'handover' WHEN '`+MajorUpgradeStatusRolledBack+`' THEN 'rollback_handover' ELSE phase END
		WHERE id = ?
	`, status, errMsg, finishedAt, status, id)
	return checkMajorUpgradeUpdate(res, err, id, "finish")
}

// ClearMajorUpgradeSnapshot forgets the rollback snapshot after it is deleted.
func (db *DB) ClearMajorUpgradeSnapshot(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `UPDATE database_major_upgrades SET snapshot_volume = '' WHERE id = ?`, id)
	return checkMajorUpgradeUpdate(res, err, id, "clear snapshot")
}

func checkMajorUpgradeUpdate(res sql.Result, err error, id, what string) error {
	if err != nil {
		return fmt.Errorf("store: %s major upgrade %q: %w", what, id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: %s major upgrade %q: %w", what, id, err)
	}
	if n == 0 {
		return ErrMajorUpgradeNotFound
	}
	return nil
}

// GetMajorUpgrade returns one upgrade attempt.
func (db *DB) GetMajorUpgrade(ctx context.Context, id string) (MajorUpgrade, error) {
	var u MajorUpgrade
	err := db.QueryRowContext(ctx, `SELECT `+majorUpgradeColumns+` FROM database_major_upgrades WHERE id = ?`, id).Scan(majorUpgradeScanArgs(&u)...)
	if errors.Is(err, sql.ErrNoRows) {
		return MajorUpgrade{}, ErrMajorUpgradeNotFound
	}
	if err != nil {
		return MajorUpgrade{}, fmt.Errorf("store: get major upgrade %q: %w", id, err)
	}
	return u, nil
}

// ListMajorUpgrades returns a database's upgrade attempts, newest first.
func (db *DB) ListMajorUpgrades(ctx context.Context, databaseName string) ([]MajorUpgrade, error) {
	return db.queryMajorUpgrades(ctx, `WHERE database_name = ? ORDER BY started_at DESC`, databaseName)
}

// ListLatestMajorUpgrades returns the newest upgrade attempt of each database.
func (db *DB) ListLatestMajorUpgrades(ctx context.Context) ([]MajorUpgrade, error) {
	return db.queryMajorUpgrades(ctx, `AS u WHERE id = (SELECT id FROM database_major_upgrades WHERE database_name = u.database_name
		ORDER BY started_at DESC, rowid DESC LIMIT 1) ORDER BY database_name`)
}

// ListMajorUpgradeSnapshots returns every upgrade that still holds a rollback
// snapshot volume, across all databases.
func (db *DB) ListMajorUpgradeSnapshots(ctx context.Context) ([]MajorUpgrade, error) {
	return db.queryMajorUpgrades(ctx, `WHERE snapshot_volume != '' ORDER BY started_at DESC`)
}

// ListRunningMajorUpgrades returns upgrades still marked running, which after a
// control plane restart are the ones it interrupted.
func (db *DB) ListRunningMajorUpgrades(ctx context.Context) ([]MajorUpgrade, error) {
	return db.queryMajorUpgrades(ctx, `WHERE status = ? ORDER BY started_at`, BackupStatusRunning)
}

func (db *DB) queryMajorUpgrades(ctx context.Context, where string, args ...any) ([]MajorUpgrade, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+majorUpgradeColumns+` FROM database_major_upgrades `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list major upgrades: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []MajorUpgrade
	for rows.Next() {
		var u MajorUpgrade
		if err := rows.Scan(majorUpgradeScanArgs(&u)...); err != nil {
			return nil, fmt.Errorf("store: scan major upgrade: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
