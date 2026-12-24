package store

import (
	"context"
	"fmt"
	"time"
)

// StaleSecret names one secret value last set before a cutoff. Scope is app,
// project, organization or environment; Owner is the app name or scope id.
type StaleSecret struct {
	Scope     string
	Owner     string
	Key       string
	UpdatedAt time.Time
}

// ListStaleSecrets returns the names and set times behind CountStaleSecrets,
// oldest first, never a value. limit caps the rows (callers pass a positive bound).
func (db *DB) ListStaleSecrets(ctx context.Context, cutoff time.Time, limit int) ([]StaleSecret, error) {
	// ref: 5e18a3c59739
	c := cutoff.UTC().Format(secretRotationCutoffLayout)
	rows, err := db.QueryContext(ctx, `
		SELECT scope, owner, env_key, updated_at FROM (
			SELECT 'app' AS scope, service_name AS owner, env_key, updated_at FROM service_secret_values WHERE updated_at < ? AND service_name NOT GLOB '_cp/compose-variables/*'
			UNION ALL
			SELECT 'project', project_id, key, updated_at FROM project_env_vars WHERE is_secret = 1 AND updated_at < ?
			UNION ALL
			SELECT 'organization', org_id, key, updated_at FROM organization_env_vars WHERE is_secret = 1 AND updated_at < ?
			UNION ALL
			SELECT 'environment', environment_id, key, updated_at FROM environment_env_vars WHERE is_secret = 1 AND updated_at < ?
		) ORDER BY updated_at, scope, owner, env_key LIMIT ?
	`, c, c, c, c, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list stale secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []StaleSecret
	for rows.Next() {
		var s StaleSecret
		var raw string
		if err := rows.Scan(&s.Scope, &s.Owner, &s.Key, &raw); err != nil {
			return nil, fmt.Errorf("store: scan stale secret: %w", err)
		}
		t, perr := time.Parse(time.RFC3339Nano, raw)
		if perr != nil {
			return nil, fmt.Errorf("store: parse stale secret time: %w", perr)
		}
		s.UpdatedAt = t
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list stale secrets: %w", err)
	}
	return out, nil
}
