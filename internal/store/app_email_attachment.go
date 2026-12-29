package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrAppEmailNotFound is returned when the app has no email provider attached.
var ErrAppEmailNotFound = errors.New("store: no email provider is attached to this app")

// ErrAppEmailExists is returned when the app already has an email provider attached.
var ErrAppEmailExists = errors.New("store: an email provider is already attached to this app")

// AppEmailAttachment links an app to a sending provider.
type AppEmailAttachment struct {
	AppName    string
	ProviderID string
	From       string
	// EnvMap maps the app's own variable names to placeholders; empty means the SMTP_* names.
	EnvMap    map[string]string
	CreatedAt time.Time
}

// GetAppEmailAttachment returns app's attachment, or ErrAppEmailNotFound.
func (db *DB) GetAppEmailAttachment(ctx context.Context, app string) (AppEmailAttachment, error) {
	// ref: 5fba7843ab6a
	a := AppEmailAttachment{AppName: app}
	var created, envMap string
	err := db.reader().QueryRowContext(ctx, `SELECT provider_id, from_address, env_map, created_at FROM app_email_attachments WHERE app_name = ?`, app).
		Scan(&a.ProviderID, &a.From, &envMap, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return AppEmailAttachment{}, ErrAppEmailNotFound
	}
	if err != nil {
		return AppEmailAttachment{}, fmt.Errorf("store: get email attachment of %q: %w", app, err)
	}
	if envMap != "" {
		if err := json.Unmarshal([]byte(envMap), &a.EnvMap); err != nil {
			return AppEmailAttachment{}, fmt.Errorf("store: get email attachment of %q: read variable map: %w", app, err)
		}
	}
	a.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return a, nil
}

// ListAppsUsingEmailProvider returns the names of the apps attached to providerID.
func (db *DB) ListAppsUsingEmailProvider(ctx context.Context, providerID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT app_name FROM app_email_attachments WHERE provider_id = ? ORDER BY app_name`, providerID)
	if err != nil {
		return nil, fmt.Errorf("store: list apps using email provider: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: list apps using email provider: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list apps using email provider: %w", err)
	}
	return out, nil
}

// AddAppEmailAttachment records a and marks the app's env as changed.
func (db *DB) AddAppEmailAttachment(ctx context.Context, a AppEmailAttachment) error {
	envMap := ""
	if len(a.EnvMap) > 0 {
		raw, err := json.Marshal(a.EnvMap)
		if err != nil {
			return fmt.Errorf("store: email attachment of %q: write variable map: %w", a.AppName, err)
		}
		envMap = string(raw)
	}
	return db.changeAppEmail(ctx, a.AppName, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_email_attachments (app_name, provider_id, from_address, env_map, created_at) VALUES (?, ?, ?, ?, ?)`,
			a.AppName, a.ProviderID, a.From, envMap, formatTime(a.CreatedAt))
		if err != nil {
			return fmt.Errorf("insert: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrAppEmailExists
		}
		return nil
	})
}

// DeleteAppEmailAttachment removes the link and marks the app's env as changed.
func (db *DB) DeleteAppEmailAttachment(ctx context.Context, app string) error {
	return db.changeAppEmail(ctx, app, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM app_email_attachments WHERE app_name = ?`, app)
		if err != nil {
			return fmt.Errorf("delete: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrAppEmailNotFound
		}
		return nil
	})
}

func (db *DB) changeAppEmail(ctx context.Context, app string, change func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: email attachment of %q: begin: %w", app, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := change(tx); err != nil {
		return fmt.Errorf("store: email attachment of %q: %w", app, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desired_services SET env_dirty = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, app); err != nil {
		return fmt.Errorf("store: email attachment of %q: mark env changed: %w", app, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: email attachment of %q: commit: %w", app, err)
	}
	return nil
}
