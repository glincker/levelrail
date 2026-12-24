package store

import (
	"context"
	"fmt"
)

// ListEphemeralServiceNames returns the services that exist only for a pull
// request preview, a branch deploy, a retained deploy copy or a deploy candidate.
func (db *DB) ListEphemeralServiceNames(ctx context.Context) (map[string]bool, error) {
	// ref: 8669235da0d5
	rows, err := db.QueryContext(ctx, `SELECT preview_app_id FROM preview_environments
		UNION SELECT deploy_app_id FROM branch_deploys
		UNION SELECT service_name FROM deploy_urls
		UNION SELECT service_name FROM deploy_candidates`)
	if err != nil {
		return nil, fmt.Errorf("store: list ephemeral services: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan ephemeral service: %w", err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list ephemeral services: %w", err)
	}
	return out, nil
}
