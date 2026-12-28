package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// ListServiceFeedHeads lists every app ListDesiredServices does, with only Name, NodeID,
// ReplicaNodes, LogDrain and the attached database's name set, so callers skip decoding full rows.
func (db *DB) ListServiceFeedHeads(ctx context.Context) ([]DesiredService, error) {
	// ref: 496450bd2ea2
	rows, err := db.reader().QueryContext(ctx, `SELECT name, node_id, replica_nodes, log_drain, database_attachment_name FROM desired_services WHERE kind <> 'ci' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list service feed heads: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DesiredService
	for rows.Next() {
		var (
			svc      DesiredService
			replicas string
			drain    sql.NullString
			database string
		)
		if err := rows.Scan(&svc.Name, &svc.NodeID, &replicas, &drain, &database); err != nil {
			return nil, fmt.Errorf("store: scan service feed head: %w", err)
		}
		if replicas != "" {
			if err := json.Unmarshal([]byte(replicas), &svc.ReplicaNodes); err != nil {
				return nil, fmt.Errorf("store: unmarshal feed head replica_nodes: %w", err)
			}
		}
		if len(svc.ReplicaNodes) == 0 {
			svc.ReplicaNodes = nil
		}
		if drain.Valid && drain.String != "" {
			if err := json.Unmarshal([]byte(drain.String), &svc.LogDrain); err != nil {
				return nil, fmt.Errorf("store: unmarshal feed head log_drain: %w", err)
			}
		}
		if database != "" {
			svc.DatabaseAttachment = &DatabaseAttachment{DatabaseName: database}
		}
		out = append(out, svc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate service feed heads: %w", err)
	}
	return out, nil
}
