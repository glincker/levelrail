package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// LatestSuccessfulDeploys returns, per named service, the finish time of its newest
// succeeded deploy attempt. A service with none is absent, which is how callers
// tell never deployed from stopped.
func (db *DB) LatestSuccessfulDeploys(ctx context.Context, services []string) (map[string]time.Time, error) {
	// ref: 4b079e70638d
	out := make(map[string]time.Time)
	if len(services) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(services)+1)
	args = append(args, DeployAttemptStatusSucceeded)
	for _, s := range services {
		args = append(args, s)
	}
	// julianday orders mixed precision RFC3339Nano correctly where text MAX does not; the bare column
	// comes from the max row, and an unparsable row yields NULL so MAX skips it.
	rows, err := db.QueryContext(ctx, `
		SELECT service_name, COALESCE(finished_at, started_at), MAX(julianday(COALESCE(finished_at, started_at)))
		FROM deploy_attempts
		WHERE status = ? AND service_name IN (?`+strings.Repeat(",?", len(services)-1)+`)
		GROUP BY service_name
	`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: latest successful deploys: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var name string
		var raw sql.NullString
		var jd sql.NullFloat64
		if err := rows.Scan(&name, &raw, &jd); err != nil {
			return nil, fmt.Errorf("store: scan latest successful deploys: %w", err)
		}
		if !raw.Valid || !jd.Valid {
			continue
		}
		// One bad row loses only its own service's fact.
		if t, err := time.Parse(time.RFC3339Nano, raw.String); err == nil {
			out[name] = t
		}
	}
	return out, rows.Err()
}
