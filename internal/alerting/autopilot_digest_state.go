package alerting

import (
	"context"
	"time"
)

const autopilotDigestKey = "autopilot-digest-sent"

// AutopilotDigestAt returns when the disk autopilot digest last went out, zero when never.
func (db *DB) AutopilotDigestAt(ctx context.Context) time.Time {
	// ref: 2e2e45bb5c0d
	var at string
	if err := db.QueryRowContext(ctx, `SELECT seeded_at FROM alert_default_seeds WHERE key = ?`, autopilotDigestKey).Scan(&at); err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return time.Time{}
	}
	return t
}

// MarkAutopilotDigest records the send time so a restart never repeats the digest early.
func (db *DB) MarkAutopilotDigest(ctx context.Context, at time.Time) {
	_, _ = db.ExecContext(ctx, `INSERT INTO alert_default_seeds (key, rule_id, seeded_at) VALUES (?, '', ?)
		ON CONFLICT(key) DO UPDATE SET seeded_at = excluded.seeded_at`, autopilotDigestKey, at.UTC().Format(time.RFC3339Nano))
}
