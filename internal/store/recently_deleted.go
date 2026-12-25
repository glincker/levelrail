package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Kinds a recently deleted row can hold.
const (
	RecentlyDeletedApp      = "app"
	RecentlyDeletedDatabase = "database"
)

// DeletedAppSecretsKey is the secrets namespace that holds a soft-deleted app's
// values for the undo window. App names cannot contain a slash, so it never collides.
func DeletedAppSecretsKey(name string) string { return "deleted-app/" + name }

// DeletedDatabaseSecretsKey is the secrets namespace that holds a soft-deleted database's
// credentials for the undo window. The slash keeps every name from reaching it.
func DeletedDatabaseSecretsKey(name string) string { return "deleted-db/" + name }

// ErrRecentlyDeletedNotFound is returned when no undo entry exists for the name.
var ErrRecentlyDeletedNotFound = errors.New("store: recently deleted entry not found")

// RecentlyDeleted is a deleted app or database kept for the undo window.
// Snapshot is the JSON of its desired record; LastBackup is a JSON reference
// to its newest successful backup, empty when it had none.
type RecentlyDeleted struct {
	Kind       string
	Name       string
	Snapshot   string
	LastBackup string
	DeletedBy  string
	DeletedAt  time.Time
}

// AddRecentlyDeleted records a delete; a repeat for the same name replaces the older entry.
func (db *DB) AddRecentlyDeleted(ctx context.Context, e RecentlyDeleted) error {
	if e.DeletedAt.IsZero() {
		e.DeletedAt = time.Now()
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO recently_deleted (kind, name, snapshot, last_backup, deleted_by, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (kind, name) DO UPDATE SET snapshot = excluded.snapshot, last_backup = excluded.last_backup,
			deleted_by = excluded.deleted_by, deleted_at = excluded.deleted_at
	`, e.Kind, e.Name, e.Snapshot, e.LastBackup, e.DeletedBy, e.DeletedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: add recently deleted %s %q: %w", e.Kind, e.Name, err)
	}
	return nil
}

// ListRecentlyDeleted returns every entry, newest delete first.
func (db *DB) ListRecentlyDeleted(ctx context.Context) ([]RecentlyDeleted, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT kind, name, snapshot, last_backup, deleted_by, deleted_at FROM recently_deleted ORDER BY deleted_at DESC, name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list recently deleted: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RecentlyDeleted
	for rows.Next() {
		e, err := scanRecentlyDeleted(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GetRecentlyDeleted returns one entry or ErrRecentlyDeletedNotFound.
func (db *DB) GetRecentlyDeleted(ctx context.Context, kind, name string) (RecentlyDeleted, error) {
	row := db.reader().QueryRowContext(ctx, `
		SELECT kind, name, snapshot, last_backup, deleted_by, deleted_at FROM recently_deleted WHERE kind = ? AND name = ?
	`, kind, name)
	e, err := scanRecentlyDeleted(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return RecentlyDeleted{}, ErrRecentlyDeletedNotFound
	}
	return e, err
}

// DeleteRecentlyDeleted drops one entry; a missing one is not an error.
func (db *DB) DeleteRecentlyDeleted(ctx context.Context, kind, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM recently_deleted WHERE kind = ? AND name = ?`, kind, name); err != nil {
		return fmt.Errorf("store: delete recently deleted %s %q: %w", kind, name, err)
	}
	return nil
}

// PurgeRecentlyDeleted removes entries deleted before cutoff and returns how many went.
func (db *DB) PurgeRecentlyDeleted(ctx context.Context, cutoff time.Time) (int, error) {
	at := cutoff.UTC().Format(time.RFC3339Nano)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: purge recently deleted: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The final purge is when kept env and config history goes.
	rows, err := tx.QueryContext(ctx, `SELECT name FROM recently_deleted WHERE kind = ? AND deleted_at < ?`, RecentlyDeletedApp, at)
	if err != nil {
		return 0, fmt.Errorf("store: purge recently deleted: %w", err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("store: purge recently deleted: %w", err)
		}
		names = append(names, n)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("store: purge recently deleted: %w", err)
	}
	if err := purgeExpiredDatabaseSecrets(ctx, tx, at); err != nil {
		return 0, fmt.Errorf("store: purge recently deleted: %w", err)
	}
	for _, n := range names {
		// Restore copies parked values to the live name first, so the parked copy always goes.
		if err := deleteServiceSecretsTx(ctx, tx, DeletedAppSecretsKey(n)); err != nil {
			return 0, fmt.Errorf("store: purge recently deleted: %w", err)
		}
		// A live name keeps its history, trace token and function data: a failed rollback leaves the app live.
		var live int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM desired_services WHERE name = ?`, n).Scan(&live); err != nil {
			return 0, fmt.Errorf("store: purge recently deleted: %w", err)
		}
		if live > 0 {
			continue
		}
		if err := deleteServiceSecretsTx(ctx, tx, TraceIngestSecretsKey(n)); err != nil {
			return 0, fmt.Errorf("store: purge recently deleted: %w", err)
		}
		if err := dropAppRevisions(ctx, tx, n); err != nil {
			return 0, fmt.Errorf("store: purge recently deleted: %w", err)
		}
		// Function webhook and key-value data are kept for the undo window, so they go with the history.
		if err := dropFunctionData(ctx, tx, n); err != nil {
			return 0, fmt.Errorf("store: purge recently deleted: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM recently_deleted WHERE deleted_at < ?`, at)
	if err != nil {
		return 0, fmt.Errorf("store: purge recently deleted: %w", err)
	}
	if err := dropStrayPredeploySettings(ctx, tx); err != nil {
		return 0, fmt.Errorf("store: purge recently deleted: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: purge recently deleted: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// purgeExpiredDatabaseSecrets erases the parked credentials of expired database undo rows, and the live
// namespace too while no database or app holds the name, so a failed erase at delete time cannot outlive the window.
func purgeExpiredDatabaseSecrets(ctx context.Context, tx *sql.Tx, at string) error {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM recently_deleted WHERE kind = ? AND deleted_at < ?`, RecentlyDeletedDatabase, at)
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			_ = rows.Close()
			return err
		}
		names = append(names, n)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, n := range names {
		if err := deleteServiceSecretsTx(ctx, tx, DeletedDatabaseSecretsKey(n)); err != nil {
			return err
		}
		var live int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM desired_databases WHERE name = ?) + (SELECT COUNT(*) FROM desired_services WHERE name = ?)`, n, n).Scan(&live); err != nil {
			return err
		}
		if live > 0 {
			continue
		}
		if err := deleteServiceSecretsTx(ctx, tx, n); err != nil {
			return err
		}
	}
	return nil
}

// TraceIngestSecretsKey is the secrets namespace of an app's trace ingest token.
func TraceIngestSecretsKey(app string) string { return "trace-ingest/" + app }

type keepRevisionsKey struct{}

// WithKeptRevisions makes DeleteDesiredService leave the app's env and config history, for a soft delete.
func WithKeptRevisions(ctx context.Context) context.Context {
	return context.WithValue(ctx, keepRevisionsKey{}, true)
}

func revisionsKept(ctx context.Context) bool {
	v, _ := ctx.Value(keepRevisionsKey{}).(bool)
	return v
}

// PurgeDeletedAppData ends a deleted app's undo window in one transaction: its undo entry, parked secrets,
// history, trace token and function data. A live app of the same name keeps its own history and data.
func (db *DB) PurgeDeletedAppData(ctx context.Context, name string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: purge deleted app data: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := deleteServiceSecretsTx(ctx, tx, DeletedAppSecretsKey(name)); err != nil {
		return fmt.Errorf("store: purge deleted app data: %w", err)
	}
	var live int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM desired_services WHERE name = ?`, name).Scan(&live); err != nil {
		return fmt.Errorf("store: purge deleted app data: %w", err)
	}
	if live == 0 {
		if err := deleteServiceSecretsTx(ctx, tx, TraceIngestSecretsKey(name)); err != nil {
			return fmt.Errorf("store: purge deleted app data: %w", err)
		}
		if err := dropAppRevisions(ctx, tx, name); err != nil {
			return fmt.Errorf("store: purge deleted app data: %w", err)
		}
		if err := dropFunctionData(ctx, tx, name); err != nil {
			return fmt.Errorf("store: purge deleted app data: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM recently_deleted WHERE kind = ? AND name = ?`, RecentlyDeletedApp, name); err != nil {
		return fmt.Errorf("store: purge deleted app data: %w", err)
	}
	return tx.Commit()
}

// PurgeAppRevisions drops the kept history of a deleted app, for a soft delete that could not reserve its name.
func (db *DB) PurgeAppRevisions(ctx context.Context, name string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: purge app revisions: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := dropAppRevisions(ctx, tx, name); err != nil {
		return fmt.Errorf("store: purge app revisions: %w", err)
	}
	return tx.Commit()
}

// dropAppRevisions removes env and config history and name-keyed settings; env snapshots are sealed per app name.
func dropAppRevisions(ctx context.Context, tx *sql.Tx, name string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_config_revisions WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("config revisions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM env_revisions WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("env revisions: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM advisor_auto_apply WHERE app_name = ?`, name); err != nil {
		return fmt.Errorf("advisor auto apply: %w", err)
	}
	// Old waiting work must not hold the next app or stack service of this name.
	const note = "cut off by a control plane restart, the app was deleted afterwards"
	if err := errors.Join(endInterruptedMoves(ctx, tx, name, note), endInterruptedRestores(ctx, tx, name, "", note)); err != nil {
		return err
	}
	return dropAppSettings(ctx, tx, name)
}

// dropFunctionData removes a function's webhook row and key-value data and token.
func dropFunctionData(ctx context.Context, tx *sql.Tx, name string) error {
	for _, q := range []string{
		`DELETE FROM function_webhooks WHERE function = ?`,
		`DELETE FROM function_kv WHERE namespace = ?`,
		`DELETE FROM function_kv_tokens WHERE namespace = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, name); err != nil {
			return fmt.Errorf("function data: %w", err)
		}
	}
	return dropFunctionCalls(ctx, tx, name)
}

func scanRecentlyDeleted(scan func(dest ...any) error) (RecentlyDeleted, error) {
	var e RecentlyDeleted
	var at string
	if err := scan(&e.Kind, &e.Name, &e.Snapshot, &e.LastBackup, &e.DeletedBy, &at); err != nil {
		return RecentlyDeleted{}, fmt.Errorf("store: scan recently deleted: %w", err)
	}
	e.DeletedAt, _ = time.Parse(time.RFC3339Nano, at)
	return e, nil
}
