package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Fixed width so added_at compares correctly as text.
const spreadCleanupTimeFormat = "2006-01-02T15:04:05.000000000Z"

// SpreadCleanupNode records a node that may hold a replica of a spread
// service outside its committed placement. Node "" is the control plane node.
type SpreadCleanupNode struct {
	ServiceName string    `json:"service_name"`
	NodeID      string    `json:"node_id"`
	AddedAt     time.Time `json:"added_at"`
	// AttemptedAt is the last failed cleanup try, zero when none ran yet.
	AttemptedAt time.Time `json:"attempted_at"`
}

// AddSpreadCleanupNode records a node for cleanup, keeping the first added_at when the row exists.
func (db *DB) AddSpreadCleanupNode(ctx context.Context, service, nodeID string) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO spread_cleanup_nodes (service_name, node_id, added_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		service, nodeID, time.Now().UTC().Format(spreadCleanupTimeFormat))
	if err != nil {
		return fmt.Errorf("store: add spread cleanup node %s on %s: %w", service, nodeID, err)
	}
	return nil
}

// TrackSpreadCleanupNode records a node a deploy is about to use, refreshing added_at so max age counts from the last deploy.
func (db *DB) TrackSpreadCleanupNode(ctx context.Context, service, nodeID string) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO spread_cleanup_nodes (service_name, node_id, added_at) VALUES (?, ?, ?)
		 ON CONFLICT (service_name, node_id) DO UPDATE SET added_at = excluded.added_at, attempted_at = ''`,
		service, nodeID, time.Now().UTC().Format(spreadCleanupTimeFormat))
	if err != nil {
		return fmt.Errorf("store: track spread cleanup node %s on %s: %w", service, nodeID, err)
	}
	return nil
}

// RecordSpreadCleanupAttempt stamps a failed cleanup try, adding the row when it is missing and keeping added_at.
func (db *DB) RecordSpreadCleanupAttempt(ctx context.Context, service, nodeID string) error {
	now := time.Now().UTC().Format(spreadCleanupTimeFormat)
	_, err := db.ExecContext(ctx,
		`INSERT INTO spread_cleanup_nodes (service_name, node_id, added_at, attempted_at) VALUES (?, ?, ?, ?)
		 ON CONFLICT (service_name, node_id) DO UPDATE SET attempted_at = excluded.attempted_at`,
		service, nodeID, now, now)
	if err != nil {
		return fmt.Errorf("store: record spread cleanup attempt %s on %s: %w", service, nodeID, err)
	}
	return nil
}

// ListSpreadCleanupNodes returns the rows of one service, or every row when service is empty.
func (db *DB) ListSpreadCleanupNodes(ctx context.Context, service string) ([]SpreadCleanupNode, error) {
	q := `SELECT service_name, node_id, added_at, attempted_at FROM spread_cleanup_nodes`
	var args []any
	if service != "" {
		q += ` WHERE service_name = ?`
		args = append(args, service)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY service_name, node_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list spread cleanup nodes: %w", err)
	}
	return scanSpreadCleanupNodes(rows)
}

// DeleteSpreadCleanupNode removes one row; a missing row is not an error.
func (db *DB) DeleteSpreadCleanupNode(ctx context.Context, service, nodeID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM spread_cleanup_nodes WHERE service_name = ? AND node_id = ?`, service, nodeID); err != nil {
		return fmt.Errorf("store: delete spread cleanup node %s on %s: %w", service, nodeID, err)
	}
	return nil
}

// DeleteSpreadCleanupNodeIfOlder removes a row only while its added_at is still before cutoff, so a
// row a parallel pass just refreshed is kept. It reports whether a row was deleted.
func (db *DB) DeleteSpreadCleanupNodeIfOlder(ctx context.Context, service, nodeID string, cutoff time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM spread_cleanup_nodes WHERE service_name = ? AND node_id = ? AND added_at < ?`,
		service, nodeID, cutoff.UTC().Format(spreadCleanupTimeFormat))
	if err != nil {
		return false, fmt.Errorf("store: expire spread cleanup node %s on %s: %w", service, nodeID, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeleteSpreadCleanupNodesForNode clears every row of a node, used when the node is removed.
func (db *DB) DeleteSpreadCleanupNodesForNode(ctx context.Context, nodeID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM spread_cleanup_nodes WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("store: clear spread cleanup rows of node %s: %w", nodeID, err)
	}
	return nil
}

// ExpireSpreadCleanupNodes drops rows added before cutoff unless keep says the node is still in the
// service's plan (nil keeps nothing), and returns the dropped rows so the caller can report them.
func (db *DB) ExpireSpreadCleanupNodes(ctx context.Context, cutoff time.Time, keep func(service, node string) bool) ([]SpreadCleanupNode, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT service_name, node_id, added_at, attempted_at FROM spread_cleanup_nodes WHERE added_at < ?`,
		cutoff.UTC().Format(spreadCleanupTimeFormat))
	if err != nil {
		return nil, fmt.Errorf("store: expire spread cleanup nodes: %w", err)
	}
	old, err := scanSpreadCleanupNodes(rows)
	if err != nil {
		return nil, err
	}
	dropped := []SpreadCleanupNode{}
	for _, n := range old {
		if keep != nil && keep(n.ServiceName, n.NodeID) {
			continue
		}
		gone, err := db.DeleteSpreadCleanupNodeIfOlder(ctx, n.ServiceName, n.NodeID, cutoff)
		if err != nil {
			return dropped, err
		}
		if gone {
			dropped = append(dropped, n)
		}
	}
	return dropped, nil
}

func scanSpreadCleanupNodes(rows *sql.Rows) ([]SpreadCleanupNode, error) {
	defer func() { _ = rows.Close() }()
	out := []SpreadCleanupNode{}
	for rows.Next() {
		var n SpreadCleanupNode
		var added, attempted string
		if err := rows.Scan(&n.ServiceName, &n.NodeID, &added, &attempted); err != nil {
			return nil, fmt.Errorf("store: scan spread cleanup node: %w", err)
		}
		var err error
		if n.AddedAt, err = time.Parse(spreadCleanupTimeFormat, added); err != nil {
			return nil, fmt.Errorf("store: spread cleanup node %s on %s has an unreadable added_at: %w", n.ServiceName, n.NodeID, err)
		}
		if attempted != "" {
			if n.AttemptedAt, err = time.Parse(spreadCleanupTimeFormat, attempted); err != nil {
				return nil, fmt.Errorf("store: spread cleanup node %s on %s has an unreadable attempted_at: %w", n.ServiceName, n.NodeID, err)
			}
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
