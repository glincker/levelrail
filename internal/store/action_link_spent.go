package store

import (
	"context"
	"fmt"
	"os"
	"time"
)

// EnvActionLinkPruneGrace overrides how long a spent row outlives its link.
const EnvActionLinkPruneGrace = "LEVELRAIL_ACTION_LINK_PRUNE_GRACE"

const defaultActionLinkPruneGrace = 5 * time.Minute

func actionLinkPruneGrace() time.Duration {
	if d, err := time.ParseDuration(os.Getenv(EnvActionLinkPruneGrace)); err == nil && d >= 0 {
		return d
	}
	return defaultActionLinkPruneGrace
}

// SpendActionLink records a link id as used. It reports false when the id was already spent,
// and drops rows whose links expired longer ago than the grace window on the same write.
func (db *DB) SpendActionLink(ctx context.Context, id string, expires, now time.Time) (bool, error) {
	// ref: a5dc46141edd
	// Grace keeps a row a clock-skewed HA peer would still accept from being pruned early.
	cutoff := now.Add(-actionLinkPruneGrace()).UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx, `DELETE FROM action_link_spent WHERE expires_at <= ?`, cutoff); err != nil {
		return false, fmt.Errorf("store: prune spent action links: %w", err)
	}
	res, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO action_link_spent (link_id, expires_at) VALUES (?, ?)`,
		id, expires.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, fmt.Errorf("store: spend action link: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: spend action link: %w", err)
	}
	return n == 1, nil
}

// ActionLinkSpent reports whether a link id was already used.
func (db *DB) ActionLinkSpent(ctx context.Context, id string) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(1) FROM action_link_spent WHERE link_id = ?`, id).Scan(&n); err != nil {
		return false, fmt.Errorf("store: read spent action link: %w", err)
	}
	return n > 0, nil
}
