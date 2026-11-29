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

// ListSpreadCleanupNodes returns the rows of one service, or every row when service is empty.
func (db *DB) ListSpreadCleanupNodes(ctx context.Context, service string) ([]SpreadCleanupNode, error) {
	q := `SELECT service_name, node_id, added_at FROM spread_cleanup_nodes`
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

// DeleteSpreadCleanupNodesForNode clears every row of a node, used when the node is removed.
func (db *DB) DeleteSpreadCleanupNodesForNode(ctx context.Context, nodeID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM spread_cleanup_nodes WHERE node_id = ?`, nodeID); err != nil {
		return fmt.Errorf("store: clear spread cleanup rows of node %s: %w", nodeID, err)
	}
	return nil
}

// ExpireSpreadCleanupNodes drops rows added before cutoff and returns them so the caller can raise an event.
func (db *DB) ExpireSpreadCleanupNodes(ctx context.Context, cutoff time.Time) ([]SpreadCleanupNode, error) {
	rows, err := db.QueryContext(ctx,
		`DELETE FROM spread_cleanup_nodes WHERE added_at < ? RETURNING service_name, node_id, added_at`,
		cutoff.UTC().Format(spreadCleanupTimeFormat))
	if err != nil {
		return nil, fmt.Errorf("store: expire spread cleanup nodes: %w", err)
	}
	return scanSpreadCleanupNodes(rows)
}

func scanSpreadCleanupNodes(rows *sql.Rows) ([]SpreadCleanupNode, error) {
	defer func() { _ = rows.Close() }()
	out := []SpreadCleanupNode{}
	for rows.Next() {
		var n SpreadCleanupNode
		var added string
		if err := rows.Scan(&n.ServiceName, &n.NodeID, &added); err != nil {
			return nil, fmt.Errorf("store: scan spread cleanup node: %w", err)
		}
		n.AddedAt, _ = time.Parse(spreadCleanupTimeFormat, added)
		out = append(out, n)
	}
	return out, rows.Err()
}
