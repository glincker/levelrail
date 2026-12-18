package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// LatestSuccessfulDeploys returns, per service, the finish time of its newest
// succeeded deploy attempt in one statement. A service with none is absent,
// which is how callers tell never deployed from stopped.
func (db *DB) LatestSuccessfulDeploys(ctx context.Context) (map[string]time.Time, error) {
	// ref: 4b079e70638d
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, MAX(COALESCE(finished_at, started_at))
		FROM deploy_attempts
		WHERE status = ?
		GROUP BY service_name
	`, DeployAttemptStatusSucceeded)
	if err != nil {
		return nil, fmt.Errorf("store: latest successful deploys: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]time.Time)
	for rows.Next() {
		var name string
		var raw sql.NullString
		if err := rows.Scan(&name, &raw); err != nil {
			return nil, fmt.Errorf("store: scan latest successful deploys: %w", err)
		}
		if !raw.Valid {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, raw.String)
		if err != nil {
			return nil, fmt.Errorf("store: parse latest successful deploy %q: %w", raw.String, err)
		}
		out[name] = t
	}
	return out, rows.Err()
}
