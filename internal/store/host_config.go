package store

import (
	"context"
	"fmt"
)

// HostConfigSnapshot is one capture of the server's configuration files.
type HostConfigSnapshot struct {
	ID, SHA256, CreatedAt string
	Files                 int
}

// AddHostConfigSnapshot records a capture.
func (db *DB) AddHostConfigSnapshot(ctx context.Context, s HostConfigSnapshot) error {
	// ref: 7dbeb8345487
	_, err := db.ExecContext(ctx, `INSERT INTO host_config_snapshots (id, sha256, files, created_at) VALUES (?,?,?,?)`, s.ID, s.SHA256, s.Files, s.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: add host config snapshot: %w", err)
	}
	return nil
}

// ListHostConfigSnapshots returns captures, newest first.
func (db *DB) ListHostConfigSnapshots(ctx context.Context) ([]HostConfigSnapshot, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, sha256, files, created_at FROM host_config_snapshots ORDER BY created_at DESC, rowid DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list host config snapshots: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HostConfigSnapshot
	for rows.Next() {
		var s HostConfigSnapshot
		if err := rows.Scan(&s.ID, &s.SHA256, &s.Files, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan host config snapshot: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list host config snapshots: %w", err)
	}
	return out, nil
}

// DeleteHostConfigSnapshot removes one capture row.
func (db *DB) DeleteHostConfigSnapshot(ctx context.Context, id string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM host_config_snapshots WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete host config snapshot: %w", err)
	}
	return nil
}
