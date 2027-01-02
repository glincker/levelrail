package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AppUpstreamOptions is how the ingress talks to one app. The zero values are the defaults.
type AppUpstreamOptions struct {
	App string
	// Protocol is "" for HTTP/1.1 or "h2c" for cleartext HTTP/2.
	Protocol string
	// MaxInFlight caps concurrent requests per replica; 0 means no cap.
	MaxInFlight int
}

// GetAppUpstreamOptions returns the app's options, the defaults when none are saved.
func (db *DB) GetAppUpstreamOptions(ctx context.Context, app string) (AppUpstreamOptions, error) {
	// ref: ea9053f9d752
	o := AppUpstreamOptions{App: app}
	err := db.QueryRowContext(ctx, `SELECT protocol, max_in_flight FROM app_upstream_options WHERE app_name = ?`, app).Scan(&o.Protocol, &o.MaxInFlight)
	if errors.Is(err, sql.ErrNoRows) {
		return o, nil
	}
	if err != nil {
		return o, fmt.Errorf("store: get app upstream options %q: %w", app, err)
	}
	return o, nil
}

// SetAppUpstreamOptions saves the app's options; all defaults removes the row.
func (db *DB) SetAppUpstreamOptions(ctx context.Context, o AppUpstreamOptions) error {
	var err error
	if o.Protocol == "" && o.MaxInFlight == 0 {
		_, err = db.ExecContext(ctx, `DELETE FROM app_upstream_options WHERE app_name = ?`, o.App)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO app_upstream_options (app_name, protocol, max_in_flight, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(app_name) DO UPDATE SET protocol = excluded.protocol, max_in_flight = excluded.max_in_flight, updated_at = excluded.updated_at`,
			o.App, o.Protocol, o.MaxInFlight, time.Now().UTC().Format(time.RFC3339))
	}
	if err != nil {
		return fmt.Errorf("store: set app upstream options %q: %w", o.App, err)
	}
	return nil
}

// ListAppUpstreamOptions returns every app with non-default options.
func (db *DB) ListAppUpstreamOptions(ctx context.Context) ([]AppUpstreamOptions, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_name, protocol, max_in_flight FROM app_upstream_options ORDER BY app_name`)
	if err != nil {
		return nil, fmt.Errorf("store: list app upstream options: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppUpstreamOptions
	for rows.Next() {
		var o AppUpstreamOptions
		if err := rows.Scan(&o.App, &o.Protocol, &o.MaxInFlight); err != nil {
			return nil, fmt.Errorf("store: scan app upstream options: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
