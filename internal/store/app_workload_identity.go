package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// AppWorkloadIdentity is one app's workload identity setting. TTLSeconds 0 means
// the runtime default.
type AppWorkloadIdentity struct {
	App        string
	Enabled    bool
	Audiences  []string
	TTLSeconds int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// GetAppWorkloadIdentity returns the app's setting, disabled with no audiences when none was saved.
func (db *DB) GetAppWorkloadIdentity(ctx context.Context, app string) (AppWorkloadIdentity, error) {
	// ref: 863418fecc6c
	// ref: 3c1f0a7d52be
	rows, err := db.QueryContext(ctx, `SELECT app, enabled, audiences, ttl_seconds, created_at, updated_at FROM app_workload_identity WHERE app = ?`, app)
	if err != nil {
		return AppWorkloadIdentity{}, fmt.Errorf("store: get workload identity %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return AppWorkloadIdentity{}, fmt.Errorf("store: get workload identity %q: %w", app, err)
		}
		return AppWorkloadIdentity{App: app, Audiences: []string{}}, nil
	}
	return scanWorkloadIdentity(rows)
}

// ListEnabledWorkloadIdentities returns every app with identity turned on.
func (db *DB) ListEnabledWorkloadIdentities(ctx context.Context) ([]AppWorkloadIdentity, error) {
	rows, err := db.QueryContext(ctx, `SELECT app, enabled, audiences, ttl_seconds, created_at, updated_at FROM app_workload_identity WHERE enabled = 1 ORDER BY app`)
	if err != nil {
		return nil, fmt.Errorf("store: list workload identities: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppWorkloadIdentity
	for rows.Next() {
		wi, err := scanWorkloadIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, wi)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list workload identities: %w", err)
	}
	return out, nil
}

// PutAppWorkloadIdentity saves the setting, keeping the original creation time.
func (db *DB) PutAppWorkloadIdentity(ctx context.Context, wi AppWorkloadIdentity) error {
	aud := wi.Audiences
	if aud == nil {
		aud = []string{}
	}
	raw, err := json.Marshal(aud)
	if err != nil {
		return fmt.Errorf("store: put workload identity %q: %w", wi.App, err)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	enabled := 0
	if wi.Enabled {
		enabled = 1
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO app_workload_identity (app, enabled, audiences, ttl_seconds, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(app) DO UPDATE SET enabled = excluded.enabled, audiences = excluded.audiences,
			ttl_seconds = excluded.ttl_seconds, updated_at = excluded.updated_at`,
		wi.App, enabled, string(raw), wi.TTLSeconds, now, now)
	if err != nil {
		return fmt.Errorf("store: put workload identity %q: %w", wi.App, err)
	}
	return nil
}

func scanWorkloadIdentity(rows *sql.Rows) (AppWorkloadIdentity, error) {
	var wi AppWorkloadIdentity
	var enabled int
	var aud, created, updated string
	if err := rows.Scan(&wi.App, &enabled, &aud, &wi.TTLSeconds, &created, &updated); err != nil {
		return AppWorkloadIdentity{}, fmt.Errorf("store: scan workload identity: %w", err)
	}
	wi.Enabled = enabled == 1
	if err := json.Unmarshal([]byte(aud), &wi.Audiences); err != nil {
		return AppWorkloadIdentity{}, fmt.Errorf("store: decode workload identity audiences %q: %w", wi.App, err)
	}
	if wi.Audiences == nil {
		wi.Audiences = []string{}
	}
	wi.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	wi.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return wi, nil
}
