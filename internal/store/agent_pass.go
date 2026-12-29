package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// SetAgentPassApps records the apps an agent's task pass may change.
func (db *DB) SetAgentPassApps(ctx context.Context, agentID string, apps []string) error {
	// ref: 50cc4e98d132
	raw, err := json.Marshal(apps)
	if err != nil {
		return fmt.Errorf("store: encode agent pass: %w", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO agent_passes (agent_id, apps) VALUES (?, ?)`, agentID, string(raw)); err != nil {
		return fmt.Errorf("store: save agent pass: %w", err)
	}
	return nil
}

// AgentPassApps is empty for an agent without a task pass.
func (db *DB) AgentPassApps(ctx context.Context, agentID string) ([]string, error) {
	var raw string
	err := db.QueryRowContext(ctx, `SELECT apps FROM agent_passes WHERE agent_id = ?`, agentID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: load agent pass: %w", err)
	}
	var apps []string
	if err := json.Unmarshal([]byte(raw), &apps); err != nil {
		return nil, fmt.Errorf("store: decode agent pass: %w", err)
	}
	return apps, nil
}
