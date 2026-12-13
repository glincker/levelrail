package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrProjectPipelineNotFound means no project pipeline has that name.
var ErrProjectPipelineNotFound = errors.New("store: project pipeline not found")

// ProjectPipeline is a pipeline definition saved at project level.
type ProjectPipeline struct {
	ProjectID string
	Name      string
	YAML      string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SaveProjectPipeline creates or replaces a project pipeline definition.
func (db *DB) SaveProjectPipeline(ctx context.Context, p ProjectPipeline) (ProjectPipeline, error) {
	// ref: e2af2cc475a6
	_, err := db.ExecContext(ctx, `
		INSERT INTO project_pipelines (project_id, name, yaml, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (project_id, name) DO UPDATE SET yaml = excluded.yaml, updated_at = excluded.updated_at
	`, p.ProjectID, p.Name, p.YAML, formatTime(p.CreatedAt), formatTime(p.UpdatedAt))
	if err != nil {
		return ProjectPipeline{}, fmt.Errorf("store: save project pipeline %q: %w", p.Name, err)
	}
	return db.GetProjectPipeline(ctx, p.ProjectID, p.Name)
}

// GetProjectPipeline returns one project pipeline or ErrProjectPipelineNotFound.
func (db *DB) GetProjectPipeline(ctx context.Context, projectID, name string) (ProjectPipeline, error) {
	var p ProjectPipeline
	var created, updated string
	err := db.QueryRowContext(ctx, `SELECT project_id, name, yaml, created_at, updated_at FROM project_pipelines WHERE project_id = ? AND name = ?`,
		projectID, name).Scan(&p.ProjectID, &p.Name, &p.YAML, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectPipeline{}, ErrProjectPipelineNotFound
	}
	if err != nil {
		return ProjectPipeline{}, fmt.Errorf("store: get project pipeline %q: %w", name, err)
	}
	p.CreatedAt, p.UpdatedAt = parseTimeOrZero(created), parseTimeOrZero(updated)
	return p, nil
}

// ListProjectPipelines returns a project's pipelines ordered by name.
func (db *DB) ListProjectPipelines(ctx context.Context, projectID string) ([]ProjectPipeline, error) {
	rows, err := db.QueryContext(ctx, `SELECT project_id, name, yaml, created_at, updated_at FROM project_pipelines WHERE project_id = ? ORDER BY name`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list project pipelines: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProjectPipeline
	for rows.Next() {
		var p ProjectPipeline
		var created, updated string
		if err := rows.Scan(&p.ProjectID, &p.Name, &p.YAML, &created, &updated); err != nil {
			return nil, fmt.Errorf("store: scan project pipeline: %w", err)
		}
		p.CreatedAt, p.UpdatedAt = parseTimeOrZero(created), parseTimeOrZero(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteProjectPipeline removes one project pipeline, or ErrProjectPipelineNotFound.
func (db *DB) DeleteProjectPipeline(ctx context.Context, projectID, name string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM project_pipelines WHERE project_id = ? AND name = ?`, projectID, name)
	if err != nil {
		return fmt.Errorf("store: delete project pipeline %q: %w", name, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrProjectPipelineNotFound
	}
	return nil
}
