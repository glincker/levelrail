package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const deployGateRunsKept = 20

// DeployGateSecretsPrefix namespaces a gate's signing secret; app names cannot contain a colon.
const DeployGateSecretsPrefix = "deploy-gate:"

// DeployGate is an app's external go-live check; its signing secret lives in the secrets store.
type DeployGate struct {
	AppName        string
	URL            string
	TimeoutSeconds int
	OnTimeout      string
}

// DeployGateRun is one call to a gate.
type DeployGateRun struct {
	DeployID  string    `json:"deploy_id"`
	Status    string    `json:"status"`
	Allowed   bool      `json:"allowed"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

// SaveDeployGate inserts or replaces an app's gate.
func (db *DB) SaveDeployGate(ctx context.Context, g DeployGate) error {
	// ref: 9f06e0fcfd57
	if _, err := db.ExecContext(ctx, `INSERT OR REPLACE INTO deploy_gates (app_name, url, timeout_seconds, on_timeout) VALUES (?,?,?,?)`,
		g.AppName, g.URL, g.TimeoutSeconds, g.OnTimeout); err != nil {
		return fmt.Errorf("store: save deploy gate: %w", err)
	}
	return nil
}

// GetDeployGate returns nil when the app has no gate.
func (db *DB) GetDeployGate(ctx context.Context, app string) (*DeployGate, error) {
	g := DeployGate{AppName: app}
	err := db.reader().QueryRowContext(ctx, `SELECT url, timeout_seconds, on_timeout FROM deploy_gates WHERE app_name = ?`, app).
		Scan(&g.URL, &g.TimeoutSeconds, &g.OnTimeout)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get deploy gate: %w", err)
	}
	return &g, nil
}

// DeleteDeployGate removes an app's gate and its history.
func (db *DB) DeleteDeployGate(ctx context.Context, app string) error {
	for _, q := range []string{`DELETE FROM deploy_gates WHERE app_name = ?`, `DELETE FROM deploy_gate_runs WHERE app_name = ?`} {
		if _, err := db.ExecContext(ctx, q, app); err != nil {
			return fmt.Errorf("store: delete deploy gate: %w", err)
		}
	}
	return nil
}

// AddDeployGateRun records one call and keeps the newest few per app.
func (db *DB) AddDeployGateRun(ctx context.Context, app string, r DeployGateRun) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO deploy_gate_runs (app_name, deploy_id, status, allowed, reason, created_at) VALUES (?,?,?,?,?,?)`,
		app, r.DeployID, r.Status, r.Allowed, r.Reason, tsString(r.CreatedAt)); err != nil {
		return fmt.Errorf("store: add deploy gate run: %w", err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM deploy_gate_runs WHERE app_name = ? AND id NOT IN (SELECT id FROM deploy_gate_runs WHERE app_name = ? ORDER BY id DESC LIMIT ?)`,
		app, app, deployGateRunsKept); err != nil {
		return fmt.Errorf("store: trim deploy gate runs: %w", err)
	}
	return nil
}

// ListDeployGateRuns returns an app's recent calls, newest first.
func (db *DB) ListDeployGateRuns(ctx context.Context, app string) ([]DeployGateRun, error) {
	rows, err := db.QueryContext(ctx, `SELECT deploy_id, status, allowed, reason, created_at FROM deploy_gate_runs WHERE app_name = ? ORDER BY id DESC`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list deploy gate runs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []DeployGateRun{}
	for rows.Next() {
		var r DeployGateRun
		var at string
		if err := rows.Scan(&r.DeployID, &r.Status, &r.Allowed, &r.Reason, &at); err != nil {
			return nil, fmt.Errorf("store: scan deploy gate run: %w", err)
		}
		r.CreatedAt, _ = time.Parse(appEventTimeFormat, at)
		out = append(out, r)
	}
	return out, rows.Err()
}
