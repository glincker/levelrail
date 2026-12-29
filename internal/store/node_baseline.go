package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrNodeBaselineNotFound is returned when a server has not reported a snapshot.
	ErrNodeBaselineNotFound = errors.New("store: node baseline not found")
	// ErrNodeBaselineChanged is returned when the snapshot is no longer the one being accepted.
	ErrNodeBaselineChanged = errors.New("store: node snapshot changed since it was read")
)

// NodeBaselineSection is one area of a snapshot. Unknown is never the same as empty.
type NodeBaselineSection struct {
	Known bool            `json:"known"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// NodeSnapshot holds hashes and small facts by section name, never file contents or keys.
type NodeSnapshot map[string]NodeBaselineSection

// NodeBaseline is a server's latest snapshot and the accepted one, nil until accepted.
type NodeBaseline struct {
	NodeID     string
	Snapshot   NodeSnapshot
	SnapshotAt time.Time
	// Revision covers the snapshot and the accepted copy, for accepting exactly what was shown.
	Revision   string
	Accepted   NodeSnapshot
	AcceptedAt time.Time
	AcceptedBy string
	// The stored text this row was read from, compared again on write.
	snapshotRaw, acceptedRaw string
}

// LocalNodeBaselineID is this server when it has no row in the nodes table.
const LocalNodeBaselineID = "local"

func nodeBaselineTable(nodeID string) string {
	if nodeID == LocalNodeBaselineID {
		return "node_baseline_local"
	}
	return "node_baselines"
}

const nodeBaselineColumns = `node_id, snapshot, snapshot_at, accepted, accepted_at, accepted_by`

func nodeSnapshotRevision(raw string) string {
	// ref: f018e85ccd64
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func scanNodeBaseline(scan func(...any) error) (NodeBaseline, error) {
	var b NodeBaseline
	var snapshot, snapshotAt, accepted, acceptedAt string
	if err := scan(&b.NodeID, &snapshot, &snapshotAt, &accepted, &acceptedAt, &b.AcceptedBy); err != nil {
		return NodeBaseline{}, err
	}
	if err := json.Unmarshal([]byte(snapshot), &b.Snapshot); err != nil {
		return NodeBaseline{}, fmt.Errorf("store: decode snapshot of node %q: %w", b.NodeID, err)
	}
	if accepted != "" {
		if err := json.Unmarshal([]byte(accepted), &b.Accepted); err != nil {
			return NodeBaseline{}, fmt.Errorf("store: decode baseline of node %q: %w", b.NodeID, err)
		}
	}
	b.Revision = nodeSnapshotRevision(snapshot + "\n" + accepted)
	b.snapshotRaw, b.acceptedRaw = snapshot, accepted
	b.SnapshotAt, _ = time.Parse(time.RFC3339, snapshotAt)
	b.AcceptedAt, _ = time.Parse(time.RFC3339, acceptedAt)
	return b, nil
}

// SaveNodeSnapshot replaces the latest snapshot and leaves the accepted one alone.
func (db *DB) SaveNodeSnapshot(ctx context.Context, nodeID string, s NodeSnapshot, at time.Time) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("store: encode snapshot of node %q: %w", nodeID, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO `+nodeBaselineTable(nodeID)+` (node_id, snapshot, snapshot_at) VALUES (?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET snapshot = excluded.snapshot, snapshot_at = excluded.snapshot_at`,
		nodeID, string(raw), at.UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("store: save snapshot of node %q: %w", nodeID, err)
	}
	return nil
}

// GetNodeBaseline returns one server's row.
func (db *DB) GetNodeBaseline(ctx context.Context, nodeID string) (NodeBaseline, error) {
	b, err := scanNodeBaseline(db.QueryRowContext(ctx, `SELECT `+nodeBaselineColumns+` FROM `+nodeBaselineTable(nodeID)+` WHERE node_id = ?`, nodeID).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeBaseline{}, ErrNodeBaselineNotFound
	}
	if err != nil {
		return NodeBaseline{}, fmt.Errorf("store: get baseline of node %q: %w", nodeID, err)
	}
	return b, nil
}

// ListNodeBaselines returns every stored row.
func (db *DB) ListNodeBaselines(ctx context.Context) ([]NodeBaseline, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+nodeBaselineColumns+` FROM node_baselines UNION ALL SELECT `+nodeBaselineColumns+` FROM node_baseline_local ORDER BY node_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list node baselines: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []NodeBaseline
	for rows.Next() {
		b, err := scanNodeBaseline(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan node baseline: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate node baselines: %w", err)
	}
	return out, nil
}

// AcceptNodeBaseline makes the snapshot shown under this revision the baseline. A section
// that is unknown now keeps what was accepted before.
func (db *DB) AcceptNodeBaseline(ctx context.Context, nodeID, revision, by string, at time.Time) error {
	b, err := db.GetNodeBaseline(ctx, nodeID)
	if err != nil {
		return err
	}
	if b.Revision != revision {
		return ErrNodeBaselineChanged
	}
	accepted := NodeSnapshot{}
	for name, section := range b.Accepted {
		accepted[name] = section
	}
	for name, section := range b.Snapshot {
		if section.Known {
			accepted[name] = section
		}
	}
	raw, err := json.Marshal(accepted)
	if err != nil {
		return fmt.Errorf("store: encode baseline of node %q: %w", nodeID, err)
	}
	res, err := db.ExecContext(ctx, `UPDATE `+nodeBaselineTable(nodeID)+` SET accepted = ?, accepted_at = ?, accepted_by = ?
		WHERE node_id = ? AND snapshot = ? AND accepted = ?`,
		string(raw), at.UTC().Format(time.RFC3339), by, nodeID, b.snapshotRaw, b.acceptedRaw)
	if err != nil {
		return fmt.Errorf("store: accept baseline of node %q: %w", nodeID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: accept baseline of node %q: %w", nodeID, err)
	}
	if n == 0 {
		return ErrNodeBaselineChanged
	}
	return nil
}
