package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Deploy AI summary states.
const (
	DeployAISummaryReady  = "ready"
	DeployAISummaryFailed = "failed"
)

// DeployAISummary is the AI written cause and next step for one failed deploy.
type DeployAISummary struct {
	DeployID  string    `json:"deploy_id"`
	AppName   string    `json:"app_name"`
	Status    string    `json:"status"`
	Cause     string    `json:"cause,omitempty"`
	NextStep  string    `json:"next_step,omitempty"`
	Provider  string    `json:"provider,omitempty"`
	Model     string    `json:"model,omitempty"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// GetDeployAISummary returns the stored summary of a deploy, or nil when there is none.
func (db *DB) GetDeployAISummary(ctx context.Context, deployID string) (*DeployAISummary, error) {
	var s DeployAISummary
	var created string
	err := db.QueryRowContext(ctx, `SELECT deploy_id, app_name, status, cause, next_step, provider, model, error, created_at
		FROM deploy_ai_summaries WHERE deploy_id = ?`, deployID).
		Scan(&s.DeployID, &s.AppName, &s.Status, &s.Cause, &s.NextStep, &s.Provider, &s.Model, &s.Error, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get deploy ai summary: %w", err)
	}
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return &s, nil
}

// SaveDeployAISummary inserts or replaces the summary of a deploy.
func (db *DB) SaveDeployAISummary(ctx context.Context, s DeployAISummary) error {
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now()
	}
	_, err := db.ExecContext(ctx, `INSERT INTO deploy_ai_summaries (deploy_id, app_name, status, cause, next_step, provider, model, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(deploy_id) DO UPDATE SET app_name = excluded.app_name, status = excluded.status, cause = excluded.cause,
			next_step = excluded.next_step, provider = excluded.provider, model = excluded.model, error = excluded.error, created_at = excluded.created_at`,
		s.DeployID, s.AppName, s.Status, s.Cause, s.NextStep, s.Provider, s.Model, s.Error, s.CreatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: save deploy ai summary: %w", err)
	}
	return nil
}
