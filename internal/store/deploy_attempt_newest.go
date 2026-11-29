package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// NewestDeployAttemptIDs returns the id of each service's newest attempt in one
// query, without loading the config snapshot or held request.
func (db *DB) NewestDeployAttemptIDs(ctx context.Context, services []string) (map[string]string, error) {
	out := make(map[string]string, len(services))
	if len(services) == 0 {
		return out, nil
	}
	names, err := json.Marshal(services)
	if err != nil {
		return nil, fmt.Errorf("store: marshal service names: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT id, service_name FROM (
			SELECT id, service_name, ROW_NUMBER() OVER (PARTITION BY service_name ORDER BY started_at DESC, id DESC) AS rn
			FROM deploy_attempts WHERE service_name IN (SELECT value FROM json_each(?))
		) WHERE rn = 1`, string(names))
	if err != nil {
		return nil, fmt.Errorf("store: newest deploy attempts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, svc string
		if err := rows.Scan(&id, &svc); err != nil {
			return nil, fmt.Errorf("store: scan newest deploy attempt: %w", err)
		}
		out[svc] = id
	}
	return out, rows.Err()
}
