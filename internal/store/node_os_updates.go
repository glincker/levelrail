package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// NodeOSUpdatesEnabled reports whether OS updates from the control plane are allowed on a node.
func (db *DB) NodeOSUpdatesEnabled(ctx context.Context, nodeID string) (bool, error) {
	// ref: 045a8e06e0b2
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM node_os_updates WHERE node_id = ?`, nodeID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: read node os updates: %w", err)
	}
	return true, nil
}

// SetNodeOSUpdates allows or forbids OS updates from the control plane on a node.
func (db *DB) SetNodeOSUpdates(ctx context.Context, nodeID string, enabled bool, by string) error {
	var err error
	if enabled {
		_, err = db.ExecContext(ctx, `INSERT INTO node_os_updates (node_id, enabled_by, enabled_at) VALUES (?, ?, ?)
			ON CONFLICT(node_id) DO NOTHING`, nodeID, by, statusTime(time.Now().UTC()))
	} else {
		_, err = db.ExecContext(ctx, `DELETE FROM node_os_updates WHERE node_id = ?`, nodeID)
	}
	if err != nil {
		return fmt.Errorf("store: set node os updates: %w", err)
	}
	return nil
}
