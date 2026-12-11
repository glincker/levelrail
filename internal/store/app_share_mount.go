package store

import (
	"context"
	"fmt"
)

// App share mount statuses: what the last mount attempt on the app's node found.
const (
	ShareMountPending = "pending"
	ShareMountReady   = "ready"
	ShareMountError   = "error"
)

// AppShareMount attaches a registered network share to an app at a container path.
type AppShareMount struct {
	ServiceName   string
	Name          string
	ShareID       string
	ContainerPath string
	// Subpath is a folder inside the share; empty mounts the share root.
	Subpath       string
	ReadOnly      bool
	LastStatus    string
	LastError     string
	LastCheckedAt string
}

const appShareMountColumns = `service_name, name, share_id, container_path, subpath, read_only, last_status, last_error, last_checked_at`

// ListAppShareMounts returns an app's share mounts ordered by name.
func (db *DB) ListAppShareMounts(ctx context.Context, serviceName string) ([]AppShareMount, error) {
	// ref: c13d88906347
	return db.queryAppShareMounts(ctx, `SELECT `+appShareMountColumns+` FROM app_share_mounts WHERE service_name = ? ORDER BY name`, serviceName)
}

// ListShareMountsByShare returns every app mount of one share.
func (db *DB) ListShareMountsByShare(ctx context.Context, shareID string) ([]AppShareMount, error) {
	return db.queryAppShareMounts(ctx, `SELECT `+appShareMountColumns+` FROM app_share_mounts WHERE share_id = ? ORDER BY service_name, name`, shareID)
}

func (db *DB) queryAppShareMounts(ctx context.Context, query, arg string) ([]AppShareMount, error) {
	rows, err := db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, fmt.Errorf("store: list app share mounts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppShareMount
	for rows.Next() {
		var m AppShareMount
		if err := rows.Scan(&m.ServiceName, &m.Name, &m.ShareID, &m.ContainerPath, &m.Subpath, &m.ReadOnly, &m.LastStatus, &m.LastError, &m.LastCheckedAt); err != nil {
			return nil, fmt.Errorf("store: scan app share mount: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate app share mounts: %w", err)
	}
	return out, nil
}

// SetAppShareMounts replaces an app's whole share mount set. New rows start pending.
func (db *DB) SetAppShareMounts(ctx context.Context, serviceName string, mounts []AppShareMount) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set share mounts of %q: %w", serviceName, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_share_mounts WHERE service_name = ?`, serviceName); err != nil {
		return fmt.Errorf("store: set share mounts of %q: %w", serviceName, err)
	}
	for _, m := range mounts {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO app_share_mounts (service_name, name, share_id, container_path, subpath, read_only)
			VALUES (?, ?, ?, ?, ?, ?)
		`, serviceName, m.Name, m.ShareID, m.ContainerPath, m.Subpath, m.ReadOnly); err != nil {
			return fmt.Errorf("store: set share mount %q of %q: %w", m.Name, serviceName, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set share mounts of %q: %w", serviceName, err)
	}
	return nil
}

// SetAppShareMountStatus records the outcome of a mount attempt.
func (db *DB) SetAppShareMountStatus(ctx context.Context, serviceName, name, status, message, checkedAt string) error {
	_, err := db.ExecContext(ctx, `
		UPDATE app_share_mounts SET last_status = ?, last_error = ?, last_checked_at = ?
		WHERE service_name = ? AND name = ?
	`, status, message, checkedAt, serviceName, name)
	if err != nil {
		return fmt.Errorf("store: set share mount status %q of %q: %w", name, serviceName, err)
	}
	return nil
}
