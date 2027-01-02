package store

import (
	"context"
	"fmt"
	"time"
)

// ProbeResult is one persisted liveness or startup probe result.
type ProbeResult struct {
	App, Kind, Target, Outcome, Reason string
	At                                 time.Time
	LatencyMS                          int64
	RestartSkipped                     bool
}

// SaveProbeResult upserts one result and keeps only the app's newest keep rows.
func (db *DB) SaveProbeResult(ctx context.Context, p ProbeResult, keep int) error {
	// ref: 5adbd6f36e3f
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: save probe result for %q: %w", p.App, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_probe_results
		(app_name, at, kind, target, outcome, reason, latency_ms, restart_skipped) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (app_name, target, kind, at) DO UPDATE SET restart_skipped = excluded.restart_skipped`,
		p.App, p.At.UnixNano(), p.Kind, p.Target, p.Outcome, p.Reason, p.LatencyMS, p.RestartSkipped); err != nil {
		return fmt.Errorf("store: save probe result for %q: %w", p.App, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_probe_results WHERE app_name = ? AND id NOT IN
		(SELECT id FROM app_probe_results WHERE app_name = ? ORDER BY at DESC, id DESC LIMIT ?)`, p.App, p.App, keep); err != nil {
		return fmt.Errorf("store: trim probe results for %q: %w", p.App, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: save probe result for %q: %w", p.App, err)
	}
	return nil
}

// DeleteProbeResults drops an app's stored history.
func (db *DB) DeleteProbeResults(ctx context.Context, app string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM app_probe_results WHERE app_name = ?`, app); err != nil {
		return fmt.Errorf("store: delete probe results for %q: %w", app, err)
	}
	return nil
}

// ListAppProbeResults returns one app's newest limit results, oldest first.
func (db *DB) ListAppProbeResults(ctx context.Context, app string, limit int) ([]ProbeResult, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_name, at, kind, target, outcome, reason, latency_ms, restart_skipped
		FROM (SELECT * FROM app_probe_results WHERE app_name = ? ORDER BY at DESC, id DESC LIMIT ?)
		ORDER BY at, id`, app, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list probe results for %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProbeResult
	for rows.Next() {
		var p ProbeResult
		var at int64
		if err := rows.Scan(&p.App, &at, &p.Kind, &p.Target, &p.Outcome, &p.Reason, &p.LatencyMS, &p.RestartSkipped); err != nil {
			return nil, fmt.Errorf("store: scan probe result: %w", err)
		}
		p.At = time.Unix(0, at).UTC()
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list probe results for %q: %w", app, err)
	}
	return out, nil
}

// ListProbeResults returns each app's newest perApp results, oldest first.
func (db *DB) ListProbeResults(ctx context.Context, perApp int) ([]ProbeResult, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_name, at, kind, target, outcome, reason, latency_ms, restart_skipped
		FROM (SELECT *, ROW_NUMBER() OVER (PARTITION BY app_name ORDER BY at DESC, id DESC) AS n FROM app_probe_results)
		WHERE n <= ? ORDER BY app_name, at, id`, perApp)
	if err != nil {
		return nil, fmt.Errorf("store: list probe results: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProbeResult
	for rows.Next() {
		var p ProbeResult
		var at int64
		if err := rows.Scan(&p.App, &at, &p.Kind, &p.Target, &p.Outcome, &p.Reason, &p.LatencyMS, &p.RestartSkipped); err != nil {
			return nil, fmt.Errorf("store: scan probe result: %w", err)
		}
		p.At = time.Unix(0, at).UTC()
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list probe results: %w", err)
	}
	return out, nil
}
