package store

import (
	"context"
	"fmt"
)

// NodeRoleClusterAgent marks a node that only serves a Kubernetes cluster relay.
const NodeRoleClusterAgent = "cluster_agent"

// SetNodeJoinTokenCluster ties a join token to one agent cluster, so enrollment binds the node to it.
func (db *DB) SetNodeJoinTokenCluster(ctx context.Context, tokenID, cluster string) error {
	if _, err := db.ExecContext(ctx, `UPDATE node_join_tokens SET k8s_cluster = ? WHERE id = ?`, cluster, tokenID); err != nil {
		return fmt.Errorf("store: set join token cluster: %w", err)
	}
	return nil
}

// NodeJoinTokenCluster returns the agent cluster a token was minted for, or "".
func (db *DB) NodeJoinTokenCluster(ctx context.Context, tokenID string) (string, error) {
	var c string
	if err := db.QueryRowContext(ctx, `SELECT k8s_cluster FROM node_join_tokens WHERE id = ?`, tokenID).Scan(&c); err != nil {
		return "", fmt.Errorf("store: join token cluster: %w", err)
	}
	return c, nil
}

// BindK8sClusterAgent records the enrolled node on a pending agent cluster. A cluster that is
// gone, not of kind agent or already bound is ErrK8sClusterNotFound, so one token binds once.
func (db *DB) BindK8sClusterAgent(ctx context.Context, cluster, nodeID string) error {
	res, err := db.ExecContext(ctx, `UPDATE k8s_clusters SET agent_node_id = ? WHERE name = ? AND kind = ? AND agent_node_id = ''`, nodeID, cluster, K8sClusterKindAgent)
	if err != nil {
		return fmt.Errorf("store: bind k8s cluster agent: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrK8sClusterNotFound
	}
	return nil
}

// SetNodeRole sets the role marker of a node; empty is an ordinary node.
func (db *DB) SetNodeRole(ctx context.Context, nodeID, role string) error {
	if _, err := db.ExecContext(ctx, `UPDATE nodes SET role = ? WHERE id = ?`, role, nodeID); err != nil {
		return fmt.Errorf("store: set node role: %w", err)
	}
	return nil
}

// NodeRole returns the role marker of a node, "" when unset or unknown.
func (db *DB) NodeRole(ctx context.Context, nodeID string) (string, error) {
	var role string
	rows, err := db.QueryContext(ctx, `SELECT role FROM nodes WHERE id = ?`, nodeID)
	if err != nil {
		return "", fmt.Errorf("store: node role: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		if err := rows.Scan(&role); err != nil {
			return "", fmt.Errorf("store: node role: %w", err)
		}
	}
	return role, rows.Err()
}

// ListNodeRoles maps node id to role for every node that has one.
func (db *DB) ListNodeRoles(ctx context.Context) (map[string]string, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT id, role FROM nodes WHERE role <> ''`)
	if err != nil {
		return nil, fmt.Errorf("store: list node roles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, fmt.Errorf("store: list node roles: %w", err)
		}
		out[id] = role
	}
	return out, rows.Err()
}

// UnbindK8sClusterAgent clears a bind made for nodeID, so a failed node save leaves no phantom node on the row.
func (db *DB) UnbindK8sClusterAgent(ctx context.Context, cluster, nodeID string) error {
	if _, err := db.ExecContext(ctx, `UPDATE k8s_clusters SET agent_node_id = '' WHERE name = ? AND agent_node_id = ?`, cluster, nodeID); err != nil {
		return fmt.Errorf("store: unbind k8s cluster agent: %w", err)
	}
	return nil
}
