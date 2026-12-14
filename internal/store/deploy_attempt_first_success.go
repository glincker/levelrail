package store

import (
	"context"
	"fmt"
	"time"
)

// SucceededDeployTimes returns, per service, the finish time of its earliest succeeded
// deploy, in one grouped query so callers never loop over apps.
func (db *DB) SucceededDeployTimes(ctx context.Context) (map[string]time.Time, error) {
	// ref: 631d2bcdf891
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, MIN(finished_at) FROM deploy_attempts
		WHERE status = ? AND finished_at IS NOT NULL AND finished_at != ''
		GROUP BY service_name`, DeployAttemptStatusSucceeded)
	if err != nil {
		return nil, fmt.Errorf("store: succeeded deploy times: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]time.Time)
	for rows.Next() {
		var name, raw string
		if err := rows.Scan(&name, &raw); err != nil {
			return nil, fmt.Errorf("store: scan succeeded deploy time: %w", err)
		}
		if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			out[name] = t
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate succeeded deploy times: %w", err)
	}
	return out, nil
}
