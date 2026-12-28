package store

import (
	"context"
	"errors"
	"fmt"
)

// ErrNodeReservationNotFound means the node has no reservation under that purpose.
var ErrNodeReservationNotFound = errors.New("store: node reservation not found")

// NodeReservation keeps CPU and memory of one node back from placement for a named purpose.
type NodeReservation struct {
	NodeID      string `json:"node_id"`
	Purpose     string `json:"purpose"`
	CPUMilli    int64  `json:"cpu_milli"`
	MemoryBytes int64  `json:"memory_bytes"`
	UpdatedBy   string `json:"updated_by,omitempty"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// ListNodeReservations returns the reservations of one node, or of every node when nodeID is empty.
func (db *DB) ListNodeReservations(ctx context.Context, nodeID string) ([]NodeReservation, error) {
	// ref: ad5770889447
	rows, err := db.QueryContext(ctx, `SELECT node_id, purpose, cpu_milli, memory_bytes, updated_by, updated_at
		FROM node_reservations WHERE (?1 = '' OR node_id = ?1) ORDER BY node_id, purpose`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("store: list node reservations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []NodeReservation{}
	for rows.Next() {
		var r NodeReservation
		if err := rows.Scan(&r.NodeID, &r.Purpose, &r.CPUMilli, &r.MemoryBytes, &r.UpdatedBy, &r.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan node reservation: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetNodeReservation creates or replaces the reservation of one purpose on a node.
func (db *DB) SetNodeReservation(ctx context.Context, r NodeReservation) error {
	if _, err := db.GetNode(ctx, r.NodeID); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO node_reservations (node_id, purpose, cpu_milli, memory_bytes, updated_by)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (node_id, purpose) DO UPDATE SET cpu_milli = excluded.cpu_milli, memory_bytes = excluded.memory_bytes,
			updated_by = excluded.updated_by, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
		r.NodeID, r.Purpose, r.CPUMilli, r.MemoryBytes, r.UpdatedBy); err != nil {
		return fmt.Errorf("store: set node reservation: %w", err)
	}
	return nil
}

// ClearNodeReservation removes one purpose from a node.
func (db *DB) ClearNodeReservation(ctx context.Context, nodeID, purpose string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM node_reservations WHERE node_id = ? AND purpose = ?`, nodeID, purpose)
	if err != nil {
		return fmt.Errorf("store: clear node reservation: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNodeReservationNotFound
	}
	return nil
}

// SumNodeReservations returns the total CPU and memory reserved on each node.
func (db *DB) SumNodeReservations(ctx context.Context) (map[string]NodeReservation, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT node_id, SUM(cpu_milli), SUM(memory_bytes) FROM node_reservations GROUP BY node_id`)
	if err != nil {
		return nil, fmt.Errorf("store: sum node reservations: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]NodeReservation{}
	for rows.Next() {
		var r NodeReservation
		if err := rows.Scan(&r.NodeID, &r.CPUMilli, &r.MemoryBytes); err != nil {
			return nil, fmt.Errorf("store: scan node reservation sum: %w", err)
		}
		out[r.NodeID] = r
	}
	return out, rows.Err()
}
