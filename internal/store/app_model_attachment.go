package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrModelAttachmentNotFound is returned when the model is not attached to the app.
var ErrModelAttachmentNotFound = errors.New("store: model is not attached to this app")

// ErrModelAttachmentExists is returned when the model or env prefix is already in use on the app.
var ErrModelAttachmentExists = errors.New("store: model attachment already exists")

// AppModelAttachment links an app to a model and the key minted for it.
type AppModelAttachment struct {
	AppName   string
	ModelName string
	EnvPrefix string
	KeyID     string
	CreatedAt time.Time
}

// ModelEnvSuffixes are the env var names injected per attachment, behind its prefix.
var ModelEnvSuffixes = []string{"BASE_URL", "NAME", "API_KEY"}

// EnvVars returns the env var names this attachment injects.
func (a AppModelAttachment) EnvVars() []string {
	// ref: ed872becff0b
	out := make([]string, len(ModelEnvSuffixes))
	for i, s := range ModelEnvSuffixes {
		out[i] = a.EnvPrefix + "_" + s
	}
	return out
}

// SecretKey is the app secret holding the model key.
func (a AppModelAttachment) SecretKey() string { return a.EnvPrefix + "_API_KEY" }

// ListAppModelAttachments returns the models attached to app, ordered by model name.
func (db *DB) ListAppModelAttachments(ctx context.Context, app string) ([]AppModelAttachment, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT app_name, model_name, env_prefix, key_id, created_at FROM app_model_attachments WHERE app_name = ? ORDER BY model_name`, app)
	if err != nil {
		return nil, fmt.Errorf("store: list model attachments of %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []AppModelAttachment
	for rows.Next() {
		var a AppModelAttachment
		var created string
		if err := rows.Scan(&a.AppName, &a.ModelName, &a.EnvPrefix, &a.KeyID, &created); err != nil {
			return nil, fmt.Errorf("store: scan model attachment of %q: %w", app, err)
		}
		a.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list model attachments of %q: %w", app, err)
	}
	return out, nil
}

// AddAppModelAttachment records a and marks the app's env as changed.
func (db *DB) AddAppModelAttachment(ctx context.Context, a AppModelAttachment) error {
	return db.changeModelAttachment(ctx, a.AppName, func(tx *sql.Tx) error {
		// One statement, so a model delete cannot slip between the check and the insert.
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO app_model_attachments (app_name, model_name, env_prefix, key_id, created_at) SELECT ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM models WHERE name = ? AND deleting = 0)`,
			a.AppName, a.ModelName, a.EnvPrefix, a.KeyID, formatTime(a.CreatedAt), a.ModelName)
		if err != nil {
			return fmt.Errorf("insert: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var live int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM models WHERE name = ? AND deleting = 0`, a.ModelName).Scan(&live); err != nil {
				return fmt.Errorf("check model: %w", err)
			}
			if live == 0 {
				return ErrModelNotFound
			}
			return ErrModelAttachmentExists
		}
		return nil
	})
}

// DeleteAppModelAttachment removes the link and marks the app's env as changed.
func (db *DB) DeleteAppModelAttachment(ctx context.Context, app, model string) error {
	return db.changeModelAttachment(ctx, app, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM app_model_attachments WHERE app_name = ? AND model_name = ?`, app, model)
		if err != nil {
			return fmt.Errorf("delete: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrModelAttachmentNotFound
		}
		return nil
	})
}

func (db *DB) changeModelAttachment(ctx context.Context, app string, change func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: model attachment of %q: begin: %w", app, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := change(tx); err != nil {
		return fmt.Errorf("store: model attachment of %q: %w", app, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE desired_services SET env_dirty = 1, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, app); err != nil {
		return fmt.Errorf("store: model attachment of %q: mark env changed: %w", app, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: model attachment of %q: commit: %w", app, err)
	}
	return nil
}
