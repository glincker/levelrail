package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// ListDeployAttemptKeysByService returns every attempt of the named services in one query,
// newest first per service. Only ID, ServiceName, Status and StartedAt are set.
func (db *DB) ListDeployAttemptKeysByService(ctx context.Context, names []string) (map[string][]DeployAttempt, error) {
	// ref: 6aebe516c4ed
	wanted, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: marshal service names: %w", err)
	}
	rows, err := db.reader().QueryContext(ctx, `
		SELECT id, service_name, status, started_at FROM deploy_attempts
		WHERE service_name IN (SELECT value FROM json_each(?))
		ORDER BY service_name, started_at DESC, id DESC`, string(wanted))
	if err != nil {
		return nil, fmt.Errorf("store: list deploy attempt keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]DeployAttempt{}
	for rows.Next() {
		var a DeployAttempt
		var started string
		if err := rows.Scan(&a.ID, &a.ServiceName, &a.Status, &started); err != nil {
			return nil, fmt.Errorf("store: scan deploy attempt key: %w", err)
		}
		if a.StartedAt, err = time.Parse(time.RFC3339Nano, started); err != nil {
			return nil, fmt.Errorf("store: parse deploy attempt start %q: %w", started, err)
		}
		out[a.ServiceName] = append(out[a.ServiceName], a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate deploy attempt keys: %w", err)
	}
	return out, nil
}

// ListDeployAttemptsLightByService returns every attempt of the named services in one
// query, newest first per service, without config snapshots.
func (db *DB) ListDeployAttemptsLightByService(ctx context.Context, names []string) (map[string][]DeployAttempt, error) {
	wanted, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: marshal service names: %w", err)
	}
	rows, err := db.queryLightAttempts(ctx, "list light deploy attempts", `
		SELECT `+deployAttemptLightColumns+` FROM deploy_attempts
		WHERE service_name IN (SELECT value FROM json_each(?))
		ORDER BY service_name, started_at DESC, id DESC`, string(wanted))
	if err != nil {
		return nil, err
	}
	out := map[string][]DeployAttempt{}
	for _, a := range rows {
		out[a.ServiceName] = append(out[a.ServiceName], a)
	}
	return out, nil
}
