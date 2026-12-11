package store

import (
	"context"
	"fmt"
	"time"
)

// DeviceGrant is one host device an admin granted to an app on one node.
type DeviceGrant struct {
	App       string
	NodeID    string
	Path      string
	GrantedBy string
	CreatedAt string
}

// ListDeviceGrants returns app's grants, ordered by path.
func (db *DB) ListDeviceGrants(ctx context.Context, app string) ([]DeviceGrant, error) {
	// ref: 1f534e689b0b
	rows, err := db.QueryContext(ctx, `SELECT app, node_id, path, granted_by, created_at FROM app_device_grants WHERE app = ? ORDER BY path, node_id`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list device grants %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []DeviceGrant
	for rows.Next() {
		var g DeviceGrant
		if err := rows.Scan(&g.App, &g.NodeID, &g.Path, &g.GrantedBy, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan device grant %q: %w", app, err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list device grants %q: %w", app, err)
	}
	return out, nil
}

// AddDeviceGrant records a grant and reports whether it is new; repeating it changes nothing.
func (db *DB) AddDeviceGrant(ctx context.Context, g DeviceGrant) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO app_device_grants (app, node_id, path, granted_by, created_at)
		SELECT ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM desired_services WHERE name = ?)
		ON CONFLICT (app, node_id, path) DO NOTHING`,
		g.App, g.NodeID, g.Path, g.GrantedBy, time.Now().UTC().Format(time.RFC3339), g.App)
	if err != nil {
		return false, fmt.Errorf("store: add device grant %q: %w", g.App, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: add device grant %q: %w", g.App, err)
	}
	return n > 0, nil
}

// RevokeDeviceGrant removes path from app on every node and reports whether anything was removed.
func (db *DB) RevokeDeviceGrant(ctx context.Context, app, path string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM app_device_grants WHERE app = ? AND path = ?`, app, path)
	if err != nil {
		return false, fmt.Errorf("store: revoke device grant %q: %w", app, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: revoke device grant %q: %w", app, err)
	}
	return n > 0, nil
}
