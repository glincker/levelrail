package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ProjectImageSigning is one project's image signature policy. Mode is off, warn, enforce or empty to follow the global default.
type ProjectImageSigning struct {
	ProjectID string
	Mode      string
	Keys      []string
	UpdatedAt time.Time
}

// SetProjectImageSigning saves or replaces a project's image signature policy.
func (db *DB) SetProjectImageSigning(ctx context.Context, p ProjectImageSigning) error {
	// ref: d946b0236f9f
	keys := p.Keys
	if keys == nil {
		keys = []string{}
	}
	raw, err := json.Marshal(keys)
	if err != nil {
		return fmt.Errorf("store: encode image signing keys: %w", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO project_image_signing (project_id, mode, keys_json, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET mode = excluded.mode, keys_json = excluded.keys_json, updated_at = excluded.updated_at
	`, p.ProjectID, p.Mode, string(raw), formatTime(time.Now().UTC())); err != nil {
		return fmt.Errorf("store: set project image signing: %w", err)
	}
	return nil
}

// GetProjectImageSigning returns a project's policy and whether it has its own.
func (db *DB) GetProjectImageSigning(ctx context.Context, projectID string) (ProjectImageSigning, bool, error) {
	p := ProjectImageSigning{ProjectID: projectID, Keys: []string{}}
	var raw, updated string
	err := db.QueryRowContext(ctx, `SELECT mode, keys_json, updated_at FROM project_image_signing WHERE project_id = ?`, projectID).
		Scan(&p.Mode, &raw, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	if err != nil {
		return p, false, fmt.Errorf("store: get project image signing: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &p.Keys); err != nil {
		return p, false, fmt.Errorf("store: decode image signing keys: %w", err)
	}
	p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return p, true, nil
}

// DeleteProjectImageSigning drops a project's policy so the global default applies again.
func (db *DB) DeleteProjectImageSigning(ctx context.Context, projectID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM project_image_signing WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("store: delete project image signing: %w", err)
	}
	return nil
}
