package store

import (
	"context"
	"fmt"
	"time"
)

// ComposeServiceOverride is a size set on one stack service that wins over the file; zero fields do not override.
type ComposeServiceOverride struct {
	Service     string
	MemoryBytes int64
	NanoCPUs    int64
	Replicas    int
}

// Empty reports that nothing is overridden.
func (o ComposeServiceOverride) Empty() bool {
	// ref: e2d41e84b23c
	return o.MemoryBytes == 0 && o.NanoCPUs == 0 && o.Replicas == 0
}

// ListComposeServiceOverrides returns appID's overrides by service key.
func (db *DB) ListComposeServiceOverrides(ctx context.Context, appID string) (map[string]ComposeServiceOverride, error) {
	rows, err := db.QueryContext(ctx, `SELECT service, memory_bytes, nano_cpus, replicas FROM compose_service_overrides WHERE app_id = ?`, appID)
	if err != nil {
		return nil, fmt.Errorf("list compose overrides: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ComposeServiceOverride{}
	for rows.Next() {
		var o ComposeServiceOverride
		if err := rows.Scan(&o.Service, &o.MemoryBytes, &o.NanoCPUs, &o.Replicas); err != nil {
			return nil, fmt.Errorf("list compose overrides: %w", err)
		}
		out[o.Service] = o
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list compose overrides: %w", err)
	}
	return out, nil
}

// SetComposeServiceOverride saves o, or removes the row when it overrides nothing.
func (db *DB) SetComposeServiceOverride(ctx context.Context, appID string, o ComposeServiceOverride) error {
	var err error
	if o.Empty() {
		_, err = db.ExecContext(ctx, `DELETE FROM compose_service_overrides WHERE app_id = ? AND service = ?`, appID, o.Service)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO compose_service_overrides (app_id, service, memory_bytes, nano_cpus, replicas, updated_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(app_id, service) DO UPDATE SET memory_bytes = excluded.memory_bytes, nano_cpus = excluded.nano_cpus, replicas = excluded.replicas, updated_at = excluded.updated_at`,
			appID, o.Service, o.MemoryBytes, o.NanoCPUs, o.Replicas, time.Now().UTC().Format(time.RFC3339))
	}
	if err != nil {
		return fmt.Errorf("set compose override: %w", err)
	}
	return nil
}
