package alerting

import (
	"context"
	"fmt"
)

// ListAllDeployTargets returns every deploy target in one statement, oldest first.
func (db *DB) ListAllDeployTargets(ctx context.Context) ([]DeployTarget, error) {
	rows, err := db.QueryContext(ctx, deployTargetSelectColumns+` ORDER BY t.created_at`)
	if err != nil {
		return nil, fmt.Errorf("alerting: list all deploy targets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []DeployTarget
	for rows.Next() {
		t, err := scanDeployTarget(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("alerting: scan deploy target row: %w", err)
		}
		out = append(out, *t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("alerting: iterate deploy target rows: %w", err)
	}
	return out, nil
}
