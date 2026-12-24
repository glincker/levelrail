package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TailscaleAuthKeyEnvKey is the envKey the auth key is stored under.
const TailscaleAuthKeyEnvKey = "auth_key"

// ErrTailscalePortTaken means another serve already uses the port.
var ErrTailscalePortTaken = errors.New("store: tailscale port is already used")

// TailscaleSecretsKey is the secrets namespace of the Tailscale auth key.
func TailscaleSecretsKey() string { return "tailscale-node" }

// TailscaleSettings is the single platform-wide row. Cleanup stays set after a
// disconnect until the node is logged out and its state is removed.
type TailscaleSettings struct {
	Enabled  bool
	Hostname string
	Tags     []string
	Cleanup  bool
}

// TailscaleServe is one published target; an empty App is the dashboard.
type TailscaleServe struct {
	App    string
	Port   int
	Funnel bool
}

// GetTailscaleSettings returns the single settings row.
func (db *DB) GetTailscaleSettings(ctx context.Context) (TailscaleSettings, error) {
	// ref: cbc50389eee2
	var s TailscaleSettings
	var tags string
	err := db.QueryRowContext(ctx, `SELECT enabled, hostname, tags, cleanup FROM tailscale_settings WHERE id = 1`).
		Scan(&s.Enabled, &s.Hostname, &tags, &s.Cleanup)
	if err != nil {
		return TailscaleSettings{}, fmt.Errorf("store: get tailscale settings: %w", err)
	}
	if tags != "" {
		s.Tags = strings.Split(tags, ",")
	}
	return s, nil
}

// TailscaleStateKept reports whether the node's stored identity is still wanted:
// it is on, or only paused with its key kept. A disconnect ends both.
func (db *DB) TailscaleStateKept(ctx context.Context) (bool, error) {
	var kept bool
	err := db.QueryRowContext(ctx, `SELECT enabled OR EXISTS (SELECT 1 FROM service_secret_values WHERE service_name = ?)
		FROM tailscale_settings WHERE id = 1`, TailscaleSecretsKey()).Scan(&kept)
	if err != nil {
		return false, fmt.Errorf("store: tailscale state: %w", err)
	}
	return kept, nil
}

// UpdateTailscaleSettings saves the switch, name and tags; it never touches a pending cleanup.
func (db *DB) UpdateTailscaleSettings(ctx context.Context, s TailscaleSettings) error {
	_, err := db.ExecContext(ctx, `UPDATE tailscale_settings SET enabled = ?, hostname = ?, tags = ? WHERE id = 1`,
		s.Enabled, s.Hostname, strings.Join(s.Tags, ","))
	if err != nil {
		return fmt.Errorf("store: update tailscale settings: %w", err)
	}
	return nil
}

// DisconnectTailscale turns the node off, forgets every serve and asks for a cleanup.
func (db *DB) DisconnectTailscale(ctx context.Context) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: disconnect tailscale: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`DELETE FROM tailscale_serves`,
		`UPDATE tailscale_settings SET enabled = 0, hostname = '', tags = '', cleanup = 1 WHERE id = 1`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("store: disconnect tailscale: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: disconnect tailscale: %w", err)
	}
	return nil
}

// FinishTailscaleCleanup records that nothing of a disconnected node is left.
func (db *DB) FinishTailscaleCleanup(ctx context.Context) error {
	if _, err := db.ExecContext(ctx, `UPDATE tailscale_settings SET cleanup = 0 WHERE id = 1`); err != nil {
		return fmt.Errorf("store: finish tailscale cleanup: %w", err)
	}
	return nil
}

// ListTailscaleServes returns the published targets by port.
func (db *DB) ListTailscaleServes(ctx context.Context) ([]TailscaleServe, error) {
	rows, err := db.QueryContext(ctx, `SELECT app, port, funnel FROM tailscale_serves ORDER BY port`)
	if err != nil {
		return nil, fmt.Errorf("store: list tailscale serves: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TailscaleServe
	for rows.Next() {
		var s TailscaleServe
		if err := rows.Scan(&s.App, &s.Port, &s.Funnel); err != nil {
			return nil, fmt.Errorf("store: scan tailscale serve: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate tailscale serves: %w", err)
	}
	return out, nil
}

// SaveTailscaleServe publishes or changes one target.
func (db *DB) SaveTailscaleServe(ctx context.Context, s TailscaleServe) error {
	_, err := db.ExecContext(ctx, `INSERT INTO tailscale_serves (app, port, funnel, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(app) DO UPDATE SET port = excluded.port, funnel = excluded.funnel`,
		s.App, s.Port, s.Funnel, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: tailscale_serves.port") {
			return ErrTailscalePortTaken
		}
		return fmt.Errorf("store: save tailscale serve: %w", err)
	}
	return nil
}

// DeleteTailscaleServe stops publishing one target; a missing row is not an error.
func (db *DB) DeleteTailscaleServe(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM tailscale_serves WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: delete tailscale serve: %w", err)
	}
	return nil
}
