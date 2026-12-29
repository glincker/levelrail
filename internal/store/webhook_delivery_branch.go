package store

import (
	"context"
	"fmt"
)

// ListUndeployedWebhookNotes returns, per app with a git source, the notes of its newest
// perService deliveries that are newer than its latest deploy, newest first. No payload is read.
func (db *DB) ListUndeployedWebhookNotes(ctx context.Context, perService int) (map[string][]string, error) {
	// ref: 9e927b2a6dd5
	rows, err := db.reader().QueryContext(ctx, `
		SELECT service_name, note FROM (
			SELECT service_name, note,
				ROW_NUMBER() OVER w AS n,
				SUM(attempt_id <> '') OVER w AS deploys
			FROM webhook_deliveries
			WHERE service_name IN (SELECT service_name FROM service_git_sources)
			WINDOW w AS (PARTITION BY service_name ORDER BY received_at DESC ROWS UNBOUNDED PRECEDING)
		) WHERE n <= ? AND deploys = 0 AND note <> '' ORDER BY service_name, n`, perService)
	if err != nil {
		return nil, fmt.Errorf("store: list undeployed webhook notes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]string{}
	for rows.Next() {
		var service, note string
		if err := rows.Scan(&service, &note); err != nil {
			return nil, fmt.Errorf("store: scan undeployed webhook note: %w", err)
		}
		out[service] = append(out[service], note)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate undeployed webhook notes: %w", err)
	}
	return out, nil
}
