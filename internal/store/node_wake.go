package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNodeWakeNotFound is returned when a node has no wake settings.
var ErrNodeWakeNotFound = errors.New("store: node wake settings not found")

// NodeWake is the Wake on LAN target of a node and when it was last woken.
type NodeWake struct {
	NodeID     string `json:"node_id"`
	MAC        string `json:"mac"`
	Broadcast  string `json:"broadcast,omitempty"`
	LastWakeAt string `json:"last_wake_at,omitempty"`
	CameUpAt   string `json:"came_up_at,omitempty"`
}

// SaveNodeWakeConfig sets the target and clears the last wake record, since it belonged to the old target.
func (db *DB) SaveNodeWakeConfig(ctx context.Context, nodeID, mac, broadcast string) error {
	// ref: 1ac6ccb099bc
	_, err := db.ExecContext(ctx, `
		INSERT INTO node_wake (node_id, mac, broadcast) VALUES (?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET mac = excluded.mac, broadcast = excluded.broadcast,
			last_wake_at = '', came_up_at = ''
	`, nodeID, mac, broadcast)
	if err != nil {
		return fmt.Errorf("store: save node wake settings %q: %w", nodeID, err)
	}
	return nil
}

// GetNodeWake returns the wake settings of a node.
func (db *DB) GetNodeWake(ctx context.Context, nodeID string) (NodeWake, error) {
	var w NodeWake
	err := db.QueryRowContext(ctx, `
		SELECT node_id, mac, broadcast, last_wake_at, came_up_at FROM node_wake WHERE node_id = ?
	`, nodeID).Scan(&w.NodeID, &w.MAC, &w.Broadcast, &w.LastWakeAt, &w.CameUpAt)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeWake{}, ErrNodeWakeNotFound
	}
	if err != nil {
		return NodeWake{}, fmt.Errorf("store: get node wake settings %q: %w", nodeID, err)
	}
	return w, nil
}

// MarkNodeWake records a sent packet and clears the previous came-up time.
func (db *DB) MarkNodeWake(ctx context.Context, nodeID, at string) error {
	res, err := db.ExecContext(ctx, `UPDATE node_wake SET last_wake_at = ?, came_up_at = '' WHERE node_id = ?`, at, nodeID)
	if err != nil {
		return fmt.Errorf("store: mark node wake %q: %w", nodeID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNodeWakeNotFound
	}
	return nil
}

// MarkNodeCameUp records the first time the node reported in after a wake.
func (db *DB) MarkNodeCameUp(ctx context.Context, nodeID, at string) error {
	_, err := db.ExecContext(ctx, `UPDATE node_wake SET came_up_at = ? WHERE node_id = ? AND came_up_at = ''`, at, nodeID)
	if err != nil {
		return fmt.Errorf("store: mark node came up %q: %w", nodeID, err)
	}
	return nil
}

// DeleteNodeWake removes the wake settings of a node.
func (db *DB) DeleteNodeWake(ctx context.Context, nodeID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM node_wake WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("store: delete node wake settings %q: %w", nodeID, err)
	}
	return nil
}
