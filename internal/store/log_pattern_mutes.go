package store

import (
	"context"
	"fmt"
)

// SetLogPatternMute silences or restores one error pattern of an app.
func (db *DB) SetLogPatternMute(ctx context.Context, app, signatureID, at string, muted bool) error {
	// ref: c4e23ed2eb29
	var err error
	if muted {
		_, err = db.ExecContext(ctx, `INSERT OR IGNORE INTO log_pattern_mutes (app, signature_id, muted_at) VALUES (?,?,?)`, app, signatureID, at)
	} else {
		_, err = db.ExecContext(ctx, `DELETE FROM log_pattern_mutes WHERE app = ? AND signature_id = ?`, app, signatureID)
	}
	if err != nil {
		return fmt.Errorf("store: set log pattern mute: %w", err)
	}
	return nil
}

// ListLogPatternMutes returns the muted pattern ids of an app.
func (db *DB) ListLogPatternMutes(ctx context.Context, app string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT signature_id FROM log_pattern_mutes WHERE app = ?`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list log pattern mutes: %w", err)
	}
	defer rows.Close() //nolint:errcheck // rows.Err is checked
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan log pattern mute: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}
