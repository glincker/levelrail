package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SSHHostKeyState is the pinned host key of an SSH provisioned node plus
// the key a later connection offered instead, if any.
type SSHHostKeyState struct {
	ProvisionID        string
	Name               string
	Pinned             string
	PendingFingerprint string
	PendingType        string
	PendingSeenAt      time.Time
}

// ErrSSHHostKeyNotPending means no pending key matches the confirmed fingerprint.
var ErrSSHHostKeyNotPending = errors.New("store: no pending ssh host key matches that fingerprint")

// RecordSSHHostKeyMismatch parks the offered key as pending. It never touches the pin.
func (db *DB) RecordSSHHostKeyMismatch(ctx context.Context, provisionID, fingerprint, keyType string, seenAt time.Time) error {
	// ref: 98fdd44ba486
	res, err := db.ExecContext(ctx, `UPDATE ssh_node_provisions
		SET pending_host_key_fingerprint = ?, pending_host_key_type = ?, pending_host_key_seen_at = ?
		WHERE id = ? AND host_key_fingerprint != ''`, fingerprint, keyType, formatTime(seenAt), provisionID)
	if err != nil {
		return fmt.Errorf("store: record ssh host key mismatch %q: %w", provisionID, err)
	}
	return rowsAffectedOrNotFound(res, ErrSSHNodeProvisionNotFound, "record ssh host key mismatch %q", provisionID)
}

// GetSSHHostKeyStateByNode returns the host key state of the provision that enrolled nodeID.
func (db *DB) GetSSHHostKeyStateByNode(ctx context.Context, nodeID string) (SSHHostKeyState, error) {
	var (
		s    SSHHostKeyState
		seen string
	)
	err := db.QueryRowContext(ctx, `SELECT id, host_key_fingerprint, pending_host_key_fingerprint, pending_host_key_type, pending_host_key_seen_at
		FROM ssh_node_provisions WHERE node_id = ? ORDER BY created_at DESC LIMIT 1`, nodeID).
		Scan(&s.ProvisionID, &s.Pinned, &s.PendingFingerprint, &s.PendingType, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return SSHHostKeyState{}, ErrSSHNodeProvisionNotFound
	}
	if err != nil {
		return SSHHostKeyState{}, fmt.Errorf("store: get ssh host key state for node %q: %w", nodeID, err)
	}
	s.PendingSeenAt, _ = time.Parse(time.RFC3339Nano, seen)
	return s, nil
}

// ListSSHHostKeyPending returns the pending host key state per node id, from each node's newest provision only.
func (db *DB) ListSSHHostKeyPending(ctx context.Context) (map[string]SSHHostKeyState, error) {
	rows, err := db.QueryContext(ctx, `SELECT node_id, id, host_key_fingerprint, pending_host_key_fingerprint, pending_host_key_type, pending_host_key_seen_at
		FROM ssh_node_provisions p WHERE node_id != '' AND pending_host_key_fingerprint != ''
		AND created_at = (SELECT MAX(q.created_at) FROM ssh_node_provisions q WHERE q.node_id = p.node_id)`)
	if err != nil {
		return nil, fmt.Errorf("store: list pending ssh host keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]SSHHostKeyState{}
	for rows.Next() {
		var (
			nodeID, seen string
			s            SSHHostKeyState
		)
		if err := rows.Scan(&nodeID, &s.ProvisionID, &s.Pinned, &s.PendingFingerprint, &s.PendingType, &seen); err != nil {
			return nil, fmt.Errorf("store: scan pending ssh host key: %w", err)
		}
		s.PendingSeenAt, _ = time.Parse(time.RFC3339Nano, seen)
		out[nodeID] = s
	}
	return out, rows.Err()
}

// AcceptSSHPendingHostKey replaces the pin with the pending key, only when the
// pending fingerprint equals confirmed. It returns the replaced pin.
func (db *DB) AcceptSSHPendingHostKey(ctx context.Context, provisionID, confirmed string) (string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("store: begin accept ssh host key: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var pinned, pending string
	err = tx.QueryRowContext(ctx, `SELECT host_key_fingerprint, pending_host_key_fingerprint FROM ssh_node_provisions WHERE id = ?`, provisionID).Scan(&pinned, &pending)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrSSHNodeProvisionNotFound
	}
	if err != nil {
		return "", fmt.Errorf("store: read pending ssh host key: %w", err)
	}
	if pending == "" || confirmed == "" || pending != confirmed {
		return "", ErrSSHHostKeyNotPending
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ssh_node_provisions SET host_key_fingerprint = pending_host_key_fingerprint,
		pending_host_key_fingerprint = '', pending_host_key_type = '', pending_host_key_seen_at = '' WHERE id = ?`, provisionID); err != nil {
		return "", fmt.Errorf("store: accept ssh host key: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("store: commit accept ssh host key: %w", err)
	}
	return pinned, nil
}

// GetSSHHostKeyStateByProvision returns the host key state of one provision, enrolled or not.
func (db *DB) GetSSHHostKeyStateByProvision(ctx context.Context, provisionID string) (SSHHostKeyState, error) {
	var (
		s    SSHHostKeyState
		seen string
	)
	err := db.QueryRowContext(ctx, `SELECT id, name, host_key_fingerprint, pending_host_key_fingerprint, pending_host_key_type, pending_host_key_seen_at
		FROM ssh_node_provisions WHERE id = ?`, provisionID).
		Scan(&s.ProvisionID, &s.Name, &s.Pinned, &s.PendingFingerprint, &s.PendingType, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return SSHHostKeyState{}, ErrSSHNodeProvisionNotFound
	}
	if err != nil {
		return SSHHostKeyState{}, fmt.Errorf("store: get ssh host key state for provision %q: %w", provisionID, err)
	}
	s.PendingSeenAt, _ = time.Parse(time.RFC3339Nano, seen)
	return s, nil
}

// ListSSHHostKeyPendingUnenrolled returns provisions with a pending key that never produced a node, such as a failed install.
func (db *DB) ListSSHHostKeyPendingUnenrolled(ctx context.Context) ([]SSHHostKeyState, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, name, host_key_fingerprint, pending_host_key_fingerprint, pending_host_key_type, pending_host_key_seen_at
		FROM ssh_node_provisions WHERE node_id = '' AND pending_host_key_fingerprint != '' ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("store: list unenrolled pending ssh host keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SSHHostKeyState
	for rows.Next() {
		var (
			s    SSHHostKeyState
			seen string
		)
		if err := rows.Scan(&s.ProvisionID, &s.Name, &s.Pinned, &s.PendingFingerprint, &s.PendingType, &seen); err != nil {
			return nil, fmt.Errorf("store: scan unenrolled pending ssh host key: %w", err)
		}
		s.PendingSeenAt, _ = time.Parse(time.RFC3339Nano, seen)
		out = append(out, s)
	}
	return out, rows.Err()
}
