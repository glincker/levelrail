package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// PatchSafetyEnabled reports whether a server backs its databases up before a patch run.
func (db *DB) PatchSafetyEnabled(ctx context.Context, nodeID string) (bool, error) {
	// ref: e6c69daebdce
	var one int
	err := db.QueryRowContext(ctx, `SELECT 1 FROM node_patch_safety WHERE node_id = ?`, nodeID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: get patch safety: %w", err)
	}
	return true, nil
}

// SetPatchSafety turns the backup before patching on or off.
func (db *DB) SetPatchSafety(ctx context.Context, nodeID string, on bool) error {
	q := `DELETE FROM node_patch_safety WHERE node_id = ?`
	if on {
		q = `INSERT OR IGNORE INTO node_patch_safety (node_id) VALUES (?)`
	}
	if _, err := db.ExecContext(ctx, q, nodeID); err != nil {
		return fmt.Errorf("store: set patch safety: %w", err)
	}
	return nil
}
