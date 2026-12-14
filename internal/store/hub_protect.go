package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// HubProtectPlan is a stored protect plan. Steps hold step metadata only, never a secret.
type HubProtectPlan struct {
	ID        string          `json:"plan_id"`
	Target    string          `json:"target"`
	App       string          `json:"app,omitempty"`
	Hostname  string          `json:"hostname"`
	Zone      string          `json:"zone"`
	Steps     json.RawMessage `json:"steps"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
}

// HubProtectRollout is one applied plan and where it stands.
type HubProtectRollout struct {
	ID          string          `json:"id"`
	PlanID      string          `json:"plan_id"`
	State       string          `json:"state"`
	Hostname    string          `json:"hostname"`
	Steps       json.RawMessage `json:"steps"`
	ExpiresAt   *time.Time      `json:"expires_at,omitempty"`
	ConfirmedAt *time.Time      `json:"confirmed_at,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// ErrHubProtectPlanNotFound means the plan does not exist, belongs to another org or has expired.
var ErrHubProtectPlanNotFound = errors.New("store: protect plan not found")

// SaveHubProtectPlan stores a plan under the scope's org and provider.
func (db *DB) SaveHubProtectPlan(ctx context.Context, sc HubScope, p HubProtectPlan) error {
	// ref: e26f56a36c3c
	steps := string(p.Steps)
	if steps == "" {
		steps = "[]"
	}
	_, err := db.ExecContext(ctx, `INSERT INTO hub_protect_plans (id, org_id, provider, target, app, hostname, zone, steps, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, sc.Org, sc.Provider, p.Target, p.App, p.Hostname, p.Zone, steps, hubNow(p.CreatedAt), hubNow(p.ExpiresAt))
	if err != nil {
		return fmt.Errorf("store: save protect plan: %w", err)
	}
	return nil
}

// GetHubProtectPlan returns a plan of the scope that has not expired at now.
func (db *DB) GetHubProtectPlan(ctx context.Context, sc HubScope, id string, now time.Time) (HubProtectPlan, error) {
	var p HubProtectPlan
	var steps, created, expires string
	err := db.QueryRowContext(ctx, `SELECT id, target, app, hostname, zone, steps, created_at, expires_at FROM hub_protect_plans
		WHERE id = ? AND org_id = ? AND provider = ?`, id, sc.Org, sc.Provider).Scan(&p.ID, &p.Target, &p.App, &p.Hostname, &p.Zone, &steps, &created, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return HubProtectPlan{}, ErrHubProtectPlanNotFound
	}
	if err != nil {
		return HubProtectPlan{}, fmt.Errorf("store: get protect plan: %w", err)
	}
	p.Steps = json.RawMessage(steps)
	p.CreatedAt, p.ExpiresAt = hubParse(created), hubParse(expires)
	if !p.ExpiresAt.After(now) {
		return HubProtectPlan{}, ErrHubProtectPlanNotFound
	}
	return p, nil
}

// PruneHubProtectPlans deletes plans that expired before the cutoff, so the table stays small.
func (db *DB) PruneHubProtectPlans(ctx context.Context, sc HubScope, before time.Time) error {
	_, err := db.ExecContext(ctx, `DELETE FROM hub_protect_plans WHERE org_id = ? AND provider = ? AND expires_at < ?`, sc.Org, sc.Provider, hubNow(before))
	if err != nil {
		return fmt.Errorf("store: prune protect plans: %w", err)
	}
	return nil
}

// LatestHubProtectRollout returns the newest rollout for a hostname, or nil when none exists.
func (db *DB) LatestHubProtectRollout(ctx context.Context, sc HubScope, hostname string) (*HubProtectRollout, error) {
	var r HubProtectRollout
	var steps, expires, confirmed, created, updated string
	err := db.QueryRowContext(ctx, `SELECT id, plan_id, state, hostname, steps, expires_at, confirmed_at, created_at, updated_at FROM hub_protect_rollouts
		WHERE org_id = ? AND provider = ? AND hostname = ? ORDER BY updated_at DESC LIMIT 1`, sc.Org, sc.Provider, hostname).
		Scan(&r.ID, &r.PlanID, &r.State, &r.Hostname, &steps, &expires, &confirmed, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get protect rollout: %w", err)
	}
	r.Steps = json.RawMessage(steps)
	r.CreatedAt, r.UpdatedAt = hubParse(created), hubParse(updated)
	if expires != "" {
		t := hubParse(expires)
		r.ExpiresAt = &t
	}
	if confirmed != "" {
		t := hubParse(confirmed)
		r.ConfirmedAt = &t
	}
	return &r, nil
}
