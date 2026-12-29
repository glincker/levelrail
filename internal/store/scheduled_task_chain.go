package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrScheduledTaskChainInvalid rejects a chain that crosses apps or forms a cycle.
var ErrScheduledTaskChainInvalid = errors.New("store: invalid job chain")

// SetScheduledTaskChain makes task id run after afterID succeeds; an empty
// afterID clears it. Both jobs must belong to one app and form no cycle.
func (db *DB) SetScheduledTaskChain(ctx context.Context, id, afterID string) error {
	// ref: 7dae71d736dd
	if afterID == "" {
		if _, err := db.ExecContext(ctx, `DELETE FROM scheduled_task_chains WHERE task_id = ?`, id); err != nil {
			return fmt.Errorf("store: clear job chain %q: %w", id, err)
		}
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set job chain %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	var same int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scheduled_tasks a, scheduled_tasks b
		WHERE a.id = ? AND b.id = ? AND a.service_name = b.service_name`, id, afterID).Scan(&same); err != nil {
		return fmt.Errorf("store: set job chain %q: %w", id, err)
	}
	if same == 0 {
		return fmt.Errorf("%w: both jobs must exist on the same app", ErrScheduledTaskChainInvalid)
	}
	seen := map[string]bool{id: true}
	for cur := afterID; cur != ""; {
		if seen[cur] {
			return fmt.Errorf("%w: this would create a cycle", ErrScheduledTaskChainInvalid)
		}
		seen[cur] = true
		var next string
		err := tx.QueryRowContext(ctx, `SELECT after_task_id FROM scheduled_task_chains WHERE task_id = ?`, cur).Scan(&next)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("store: set job chain %q: %w", id, err)
		}
		cur = next
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO scheduled_task_chains (task_id, after_task_id) VALUES (?, ?)
		ON CONFLICT(task_id) DO UPDATE SET after_task_id = excluded.after_task_id`, id, afterID); err != nil {
		return fmt.Errorf("store: set job chain %q: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set job chain %q: commit: %w", id, err)
	}
	return nil
}

// ListScheduledTaskChains maps each chained job ID to the job it runs after.
func (db *DB) ListScheduledTaskChains(ctx context.Context) (map[string]string, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT task_id, after_task_id FROM scheduled_task_chains`)
	if err != nil {
		return nil, fmt.Errorf("store: list job chains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]string{}
	for rows.Next() {
		var id, after string
		if err := rows.Scan(&id, &after); err != nil {
			return nil, fmt.Errorf("store: list job chains: %w", err)
		}
		out[id] = after
	}
	return out, rows.Err()
}

// ClaimScheduledTaskChainFire records that upstreamRunID started task id;
// false means it already did.
func (db *DB) ClaimScheduledTaskChainFire(ctx context.Context, id, upstreamRunID string, at time.Time) (bool, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO scheduled_task_chain_fires (task_id, upstream_run_id, fired_at)
		VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, id, upstreamRunID, formatTime(at))
	if err != nil {
		return false, fmt.Errorf("store: claim job chain fire %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: claim job chain fire %q: %w", id, err)
	}
	return n > 0, nil
}
