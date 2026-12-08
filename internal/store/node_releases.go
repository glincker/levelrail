package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrNodeReleaseNotFound is returned when a node was never released.
var ErrNodeReleaseNotFound = errors.New("store: node release not found")

// NodeRelease is a released node's re-issue state. Record is empty until a signed record exists.
type NodeRelease struct {
	NodeID     string
	ProfileID  string
	ToKeyID    string
	Provider   string
	MachineID  string
	KeyRemoved bool
	Warning    string
	Record     string
	// ReleaseID and FirstIssuedAt stay fixed across re-issues of one release.
	ReleaseID     string
	FirstIssuedAt string
}

// SaveNodeRelease inserts or replaces the release state of a node.
func (db *DB) SaveNodeRelease(ctx context.Context, r NodeRelease) error {
	// ref: 1afa6f1316c8
	_, err := db.ExecContext(ctx, `INSERT INTO node_releases (node_id, profile_id, to_key_id, provider, machine_id, key_removed, warning, record, release_id, first_issued_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET profile_id = excluded.profile_id, to_key_id = excluded.to_key_id, provider = excluded.provider,
			machine_id = excluded.machine_id, key_removed = excluded.key_removed, warning = excluded.warning, record = excluded.record,
			release_id = excluded.release_id, first_issued_at = excluded.first_issued_at, updated_at = excluded.updated_at`,
		r.NodeID, r.ProfileID, r.ToKeyID, r.Provider, r.MachineID, r.KeyRemoved, r.Warning, r.Record, r.ReleaseID, r.FirstIssuedAt, formatTime(time.Now()))
	if err != nil {
		return fmt.Errorf("store: save node release %q: %w", r.NodeID, err)
	}
	return nil
}

// GetNodeRelease returns the release state of a node.
func (db *DB) GetNodeRelease(ctx context.Context, nodeID string) (NodeRelease, error) {
	var r NodeRelease
	err := db.QueryRowContext(ctx, `SELECT node_id, profile_id, to_key_id, provider, machine_id, key_removed, warning, record, release_id, first_issued_at FROM node_releases WHERE node_id = ?`, nodeID).
		Scan(&r.NodeID, &r.ProfileID, &r.ToKeyID, &r.Provider, &r.MachineID, &r.KeyRemoved, &r.Warning, &r.Record, &r.ReleaseID, &r.FirstIssuedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeRelease{}, ErrNodeReleaseNotFound
	}
	if err != nil {
		return NodeRelease{}, fmt.Errorf("store: get node release %q: %w", nodeID, err)
	}
	return r, nil
}

// DeleteNodeReleasesByProfile forgets releases of a profile once its machine is held here again.
func (db *DB) DeleteNodeReleasesByProfile(ctx context.Context, profileID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM node_releases WHERE profile_id = ?`, profileID); err != nil {
		return fmt.Errorf("store: delete node releases of profile %q: %w", profileID, err)
	}
	return nil
}
