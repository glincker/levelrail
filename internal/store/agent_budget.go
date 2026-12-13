package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
)

// Agent action kinds a daily budget can cap.
const (
	AgentActionDeploy = "deploy"
	AgentActionDelete = "delete"
	// AgentActionGitWrite is a commit or pull request written to a connected repository; it has no cap, only the hold.
	AgentActionGitWrite = "git_write"
)

// AgentBudget is an agent's daily caps and today's use; a cap of 0 means no cap.
type AgentBudget struct {
	MaxDeploysPerDay int
	MaxDeletesPerDay int
	UsedDeploys      int
	UsedDeletes      int
	// OnExceed is what happens to an action past its cap: refuse (default) or hold for approval.
	OnExceed string
}

// Agent over-cap behaviours.
const (
	AgentOnExceedRefuse = "refuse"
	AgentOnExceedHold   = "hold"
)

// GetAgentBudget returns the caps and the counts for the given UTC day.
func (db *DB) GetAgentBudget(ctx context.Context, id, day string) (AgentBudget, error) {
	// ref: de0b998b355d
	var b AgentBudget
	err := db.QueryRowContext(ctx, `SELECT max_deploys_per_day, max_deletes_per_day, on_exceed FROM agents WHERE id = ?`, id).Scan(&b.MaxDeploysPerDay, &b.MaxDeletesPerDay, &b.OnExceed)
	if errors.Is(err, sql.ErrNoRows) {
		return AgentBudget{}, ErrAgentNotFound
	}
	if err != nil {
		return AgentBudget{}, fmt.Errorf("store: read agent budget %q: %w", id, err)
	}
	rows, err := db.QueryContext(ctx, `SELECT kind, count FROM agent_action_counts WHERE agent_id = ? AND day = ?`, id, day)
	if err != nil {
		return AgentBudget{}, fmt.Errorf("store: read agent action counts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var kind string
		var n int
		if err := rows.Scan(&kind, &n); err != nil {
			return AgentBudget{}, fmt.Errorf("store: scan agent action count: %w", err)
		}
		switch kind {
		case AgentActionDeploy:
			b.UsedDeploys = n
		case AgentActionDelete:
			b.UsedDeletes = n
		}
	}
	return b, rows.Err()
}

// SetAgentBudget stores the caps of one agent.
func (db *DB) SetAgentBudget(ctx context.Context, id string, maxDeploys, maxDeletes int) error {
	res, err := db.ExecContext(ctx, `UPDATE agents SET max_deploys_per_day = ?, max_deletes_per_day = ? WHERE id = ?`, maxDeploys, maxDeletes, id)
	if err != nil {
		return fmt.Errorf("store: set agent budget %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAgentNotFound
	}
	return nil
}

// ConsumeAgentAction counts one action against the day and reports false, counting nothing,
// when the cap (0 for none) is already used up. The check and the increment are one statement.
func (db *DB) ConsumeAgentAction(ctx context.Context, id, day, kind string, limit int) (bool, error) {
	if limit <= 0 {
		limit = math.MaxInt32
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO agent_action_counts (agent_id, day, kind, count) VALUES (?, ?, ?, 1)
		ON CONFLICT (agent_id, day, kind) DO UPDATE SET count = count + 1 WHERE count < ?`, id, day, kind, limit)
	if err != nil {
		return false, fmt.Errorf("store: count agent action: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: count agent action: %w", err)
	}
	if n > 0 {
		// Old days are never read again, so each count drops the stale rows of this agent.
		_, _ = db.ExecContext(ctx, `DELETE FROM agent_action_counts WHERE agent_id = ? AND day < ?`, id, day)
	}
	return n > 0, nil
}

// RecordReleasedAgentAction counts an action a person approved past the cap, so used_* shows what really ran.
func (db *DB) RecordReleasedAgentAction(ctx context.Context, id, day, kind string) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO agent_action_counts (agent_id, day, kind, count) VALUES (?, ?, ?, 1)
		ON CONFLICT (agent_id, day, kind) DO UPDATE SET count = count + 1`, id, day, kind)
	if err != nil {
		return fmt.Errorf("store: record released agent action: %w", err)
	}
	return nil
}

// SetAgentOnExceed stores what happens to an action past the agent's cap.
func (db *DB) SetAgentOnExceed(ctx context.Context, id, onExceed string) error {
	if onExceed != AgentOnExceedRefuse && onExceed != AgentOnExceedHold {
		return fmt.Errorf("store: on_exceed must be %q or %q", AgentOnExceedRefuse, AgentOnExceedHold)
	}
	res, err := db.ExecContext(ctx, `UPDATE agents SET on_exceed = ? WHERE id = ?`, onExceed, id)
	if err != nil {
		return fmt.Errorf("store: set agent on_exceed %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAgentNotFound
	}
	return nil
}
