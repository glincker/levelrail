package store

import (
	"context"
	"fmt"
)

// ListFeatureFlags returns every app's feature flags in one statement, oldest first.
func (db *DB) ListFeatureFlags(ctx context.Context) ([]FeatureFlag, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT id, key, name, description, service_name, enabled, rollout_percentage, created_at, updated_at, environment_values, rules
		FROM feature_flags
		ORDER BY created_at
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list feature flags: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []FeatureFlag
	for rows.Next() {
		f, err := scanFeatureFlag(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan feature flag row: %w", err)
		}
		out = append(out, *f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate feature flag rows: %w", err)
	}
	return out, nil
}
