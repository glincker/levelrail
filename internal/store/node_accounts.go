package store

import (
	"context"
	"fmt"
)

// AccountUndo is a login removal that reverts at Deadline unless confirmed.
type AccountUndo struct {
	ID, NodeID, Username, Kind, Removed, Deadline string
}

// SeeAccountSubjects records new accounts and keys and returns when each was first seen.
func (db *DB) SeeAccountSubjects(ctx context.Context, nodeID string, subjects []string, now string) (map[string]string, error) {
	// ref: 7d6ea85edd61
	for _, s := range subjects {
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO node_account_seen (node_id, subject, first_seen) VALUES (?,?,?)`, nodeID, s, now); err != nil {
			return nil, fmt.Errorf("store: record account subject: %w", err)
		}
	}
	rows, err := db.QueryContext(ctx, `SELECT subject, first_seen FROM node_account_seen WHERE node_id = ?`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("store: list account subjects: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	out := map[string]string{}
	for rows.Next() {
		var subject, at string
		if err := rows.Scan(&subject, &at); err != nil {
			return nil, fmt.Errorf("store: scan account subject: %w", err)
		}
		out[subject] = at
	}
	return out, rows.Err()
}

// SaveAccountUndo records a pending removal.
func (db *DB) SaveAccountUndo(ctx context.Context, u AccountUndo) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO node_account_undos (id, node_id, username, kind, removed, deadline) VALUES (?,?,?,?,?,?)`,
		u.ID, u.NodeID, u.Username, u.Kind, u.Removed, u.Deadline); err != nil {
		return fmt.Errorf("store: save account undo: %w", err)
	}
	return nil
}

// ListAccountUndos returns every pending removal.
func (db *DB) ListAccountUndos(ctx context.Context) ([]AccountUndo, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, node_id, username, kind, removed, deadline FROM node_account_undos ORDER BY deadline`)
	if err != nil {
		return nil, fmt.Errorf("store: list account undos: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	var out []AccountUndo
	for rows.Next() {
		var u AccountUndo
		if err := rows.Scan(&u.ID, &u.NodeID, &u.Username, &u.Kind, &u.Removed, &u.Deadline); err != nil {
			return nil, fmt.Errorf("store: scan account undo: %w", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DeleteAccountUndo drops a pending removal; false means it was already gone.
func (db *DB) DeleteAccountUndo(ctx context.Context, id string) (bool, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM node_account_undos WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("store: delete account undo: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
