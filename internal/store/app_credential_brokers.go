package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrBrokerNotFound is returned when an app has no broker route by that name.
var ErrBrokerNotFound = errors.New("store: credential broker not found")

// AppBroker is one credential broker route. SecretName names an app secret; the value is never stored here.
type AppBroker struct {
	App         string    `json:"app"`
	Name        string    `json:"name"`
	Upstream    string    `json:"upstream"`
	Header      string    `json:"header"`
	ValuePrefix string    `json:"value_prefix,omitempty"`
	SecretName  string    `json:"secret_name"`
	BaseURLEnv  string    `json:"base_url_env,omitempty"`
	KeyEnv      string    `json:"key_env,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// ListAppBrokers returns an app's broker routes ordered by name.
func (db *DB) ListAppBrokers(ctx context.Context, app string) ([]AppBroker, error) {
	// ref: a6ee5a37b750
	rows, err := db.QueryContext(ctx, `SELECT app, name, upstream, header, value_prefix, secret_name, base_url_env, key_env, created_at, updated_at
		FROM app_credential_brokers WHERE app = ? ORDER BY name`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list credential brokers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []AppBroker{}
	for rows.Next() {
		var b AppBroker
		var created, updated string
		if err := rows.Scan(&b.App, &b.Name, &b.Upstream, &b.Header, &b.ValuePrefix, &b.SecretName, &b.BaseURLEnv, &b.KeyEnv, &created, &updated); err != nil {
			return nil, fmt.Errorf("store: scan credential broker: %w", err)
		}
		b.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		b.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, b)
	}
	return out, rows.Err()
}

// UpsertAppBroker creates or replaces one route, keeping its creation time.
func (db *DB) UpsertAppBroker(ctx context.Context, b AppBroker, now time.Time) error {
	ts := now.UTC().Format(time.RFC3339Nano)
	_, err := db.ExecContext(ctx, `INSERT INTO app_credential_brokers
		(app, name, upstream, header, value_prefix, secret_name, base_url_env, key_env, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (app, name) DO UPDATE SET upstream = excluded.upstream, header = excluded.header,
			value_prefix = excluded.value_prefix, secret_name = excluded.secret_name,
			base_url_env = excluded.base_url_env, key_env = excluded.key_env, updated_at = excluded.updated_at`,
		b.App, b.Name, b.Upstream, b.Header, b.ValuePrefix, b.SecretName, b.BaseURLEnv, b.KeyEnv, ts, ts)
	if err != nil {
		return fmt.Errorf("store: save credential broker: %w", err)
	}
	return nil
}

// DeleteAppBroker removes one route.
func (db *DB) DeleteAppBroker(ctx context.Context, app, name string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM app_credential_brokers WHERE app = ? AND name = ?`, app, name)
	if err != nil {
		return fmt.Errorf("store: delete credential broker: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBrokerNotFound
	}
	return nil
}
