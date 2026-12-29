package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNodeMaintenanceNotFound means no node maintenance window has that id.
var ErrNodeMaintenanceNotFound = errors.New("store: node maintenance window not found")

// Node maintenance window states.
const (
	NodeMaintenancePending = "pending"
	NodeMaintenanceActive  = "active"
)

// NodeMaintenance is one scheduled maintenance of a node. Cordoned records that the window,
// not the operator, cordoned the node, so only then does the end uncordon it.
type NodeMaintenance struct {
	ID           string
	NodeID       string
	StartsAt     time.Time
	EndsAt       time.Time
	Reason       string
	Weekly       bool
	Drain        bool
	State        string
	Cordoned     bool
	DrainStarted bool
	CreatedBy    string
	CreatedAt    time.Time
}

const nodeMaintenanceColumns = `id, node_id, starts_at, ends_at, reason, weekly, drain, state, cordoned, drain_started, created_by, created_at`

func scanNodeMaintenance(scan func(dest ...any) error) (NodeMaintenance, error) {
	// ref: 50ae7e3e37f9
	var (
		w                          NodeMaintenance
		starts, ends, created      string
		weekly, drain, cord, drstr int
	)
	if err := scan(&w.ID, &w.NodeID, &starts, &ends, &w.Reason, &weekly, &drain, &w.State, &cord, &drstr, &w.CreatedBy, &created); err != nil {
		return NodeMaintenance{}, err
	}
	w.Weekly, w.Drain, w.Cordoned, w.DrainStarted = weekly != 0, drain != 0, cord != 0, drstr != 0
	var err error
	if w.StartsAt, err = time.Parse(time.RFC3339Nano, starts); err != nil {
		return NodeMaintenance{}, fmt.Errorf("parse starts_at: %w", err)
	}
	if w.EndsAt, err = time.Parse(time.RFC3339Nano, ends); err != nil {
		return NodeMaintenance{}, fmt.Errorf("parse ends_at: %w", err)
	}
	if w.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return NodeMaintenance{}, fmt.Errorf("parse created_at: %w", err)
	}
	return w, nil
}

// InsertNodeMaintenance stores a new pending window for an existing node and mints its id.
func (db *DB) InsertNodeMaintenance(ctx context.Context, w NodeMaintenance) (NodeMaintenance, error) {
	if _, err := db.GetNode(ctx, w.NodeID); err != nil {
		return NodeMaintenance{}, err
	}
	id, err := NewStatusID("nmw_")
	if err != nil {
		return NodeMaintenance{}, err
	}
	w.ID, w.State, w.CreatedAt = id, NodeMaintenancePending, time.Now().UTC()
	_, err = db.ExecContext(ctx, `INSERT INTO node_maintenance_windows (`+nodeMaintenanceColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?)`,
		w.ID, w.NodeID, statusTime(w.StartsAt), statusTime(w.EndsAt), w.Reason, boolInt(w.Weekly), boolInt(w.Drain),
		w.State, w.CreatedBy, statusTime(w.CreatedAt))
	if err != nil {
		return NodeMaintenance{}, fmt.Errorf("store: insert node maintenance: %w", err)
	}
	return w, nil
}

// GetNodeMaintenance returns one window or ErrNodeMaintenanceNotFound.
func (db *DB) GetNodeMaintenance(ctx context.Context, id string) (NodeMaintenance, error) {
	w, err := scanNodeMaintenance(db.QueryRowContext(ctx, `SELECT `+nodeMaintenanceColumns+` FROM node_maintenance_windows WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeMaintenance{}, ErrNodeMaintenanceNotFound
	}
	if err != nil {
		return NodeMaintenance{}, fmt.Errorf("store: get node maintenance: %w", err)
	}
	return w, nil
}

// ListNodeMaintenance returns the windows of one node, or of every node when nodeID is empty, soonest first.
func (db *DB) ListNodeMaintenance(ctx context.Context, nodeID string) ([]NodeMaintenance, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT `+nodeMaintenanceColumns+` FROM node_maintenance_windows
		WHERE (?1 = '' OR node_id = ?1) ORDER BY starts_at, id`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("store: list node maintenance: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []NodeMaintenance{}
	for rows.Next() {
		w, err := scanNodeMaintenance(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan node maintenance: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// SaveNodeMaintenanceProgress persists what the worker changed: the range of a rolled weekly
// window, its state and the cordon and drain markers.
func (db *DB) SaveNodeMaintenanceProgress(ctx context.Context, w NodeMaintenance) error {
	res, err := db.ExecContext(ctx, `UPDATE node_maintenance_windows
		SET starts_at = ?, ends_at = ?, state = ?, cordoned = ?, drain_started = ? WHERE id = ?`,
		statusTime(w.StartsAt), statusTime(w.EndsAt), w.State, boolInt(w.Cordoned), boolInt(w.DrainStarted), w.ID)
	if err != nil {
		return fmt.Errorf("store: save node maintenance: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNodeMaintenanceNotFound
	}
	return nil
}

// DeleteNodeMaintenance removes a window.
func (db *DB) DeleteNodeMaintenance(ctx context.Context, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM node_maintenance_windows WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete node maintenance: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNodeMaintenanceNotFound
	}
	return nil
}
