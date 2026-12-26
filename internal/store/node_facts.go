package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// NodeFacts is what a server last reported about itself. Self-reported: never grants trust.
type NodeFacts struct {
	OS               string   `json:"os,omitempty"`
	Arch             string   `json:"arch,omitempty"`
	OSID             string   `json:"os_id,omitempty"`
	OSVersion        string   `json:"os_version,omitempty"`
	OSName           string   `json:"os_name,omitempty"`
	Kernel           string   `json:"kernel,omitempty"`
	DockerVersion    string   `json:"docker_version,omitempty"`
	CPUCores         uint32   `json:"cpu_cores,omitempty"`
	MemoryTotalBytes uint64   `json:"memory_total_bytes,omitempty"`
	DiskTotalBytes   uint64   `json:"disk_total_bytes,omitempty"`
	Disks            []string `json:"disks,omitempty"`
	// Zero or empty means unknown.
	BootUnixSeconds int64           `json:"boot_unix_seconds,omitempty"`
	Interfaces      []NodeInterface `json:"interfaces,omitempty"`
}

// NodeInterface is one reported host interface and its IP addresses.
type NodeInterface struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
}

// NodeFactsRow is one stored row; UpdatedAt is when the facts last changed.
type NodeFactsRow struct {
	NodeID    string
	Facts     NodeFacts
	UpdatedAt time.Time
}

// SaveNodeFacts replaces a node's facts.
func (db *DB) SaveNodeFacts(ctx context.Context, nodeID string, f NodeFacts, at time.Time) error {
	// ref: c038317be2e2
	raw, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("store: encode facts of node %q: %w", nodeID, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO node_facts (node_id, facts, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET facts = excluded.facts, updated_at = excluded.updated_at`,
		nodeID, string(raw), at.UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("store: save facts of node %q: %w", nodeID, err)
	}
	return nil
}

// ListNodeFacts returns every stored row.
func (db *DB) ListNodeFacts(ctx context.Context) ([]NodeFactsRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT node_id, facts, updated_at FROM node_facts ORDER BY node_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list node facts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []NodeFactsRow
	for rows.Next() {
		var r NodeFactsRow
		var raw, at string
		if err := rows.Scan(&r.NodeID, &raw, &at); err != nil {
			return nil, fmt.Errorf("store: scan node facts: %w", err)
		}
		if err := json.Unmarshal([]byte(raw), &r.Facts); err != nil {
			return nil, fmt.Errorf("store: decode facts of node %q: %w", r.NodeID, err)
		}
		r.UpdatedAt, _ = time.Parse(time.RFC3339, at)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate node facts: %w", err)
	}
	return out, nil
}
