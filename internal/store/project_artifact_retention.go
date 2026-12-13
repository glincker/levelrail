package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ProjectArtifactRetention is one project's pipeline artifact limits; 0 means no limit on that axis.
type ProjectArtifactRetention struct {
	ProjectID string
	KeepRuns  int
	KeepDays  int
	UpdatedAt time.Time
}

// SetProjectArtifactRetention saves or replaces a project's limits.
func (db *DB) SetProjectArtifactRetention(ctx context.Context, r ProjectArtifactRetention) error {
	// ref: 9234b29a22e6
	if _, err := db.ExecContext(ctx, `
		INSERT INTO project_artifact_retention (project_id, keep_runs, keep_days, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET keep_runs = excluded.keep_runs, keep_days = excluded.keep_days, updated_at = excluded.updated_at
	`, r.ProjectID, r.KeepRuns, r.KeepDays, formatTime(time.Now().UTC())); err != nil {
		return fmt.Errorf("store: set project artifact retention: %w", err)
	}
	return nil
}

// GetProjectArtifactRetention returns a project's limits and whether it has its own.
func (db *DB) GetProjectArtifactRetention(ctx context.Context, projectID string) (ProjectArtifactRetention, bool, error) {
	r := ProjectArtifactRetention{ProjectID: projectID}
	var updated string
	err := db.QueryRowContext(ctx, `SELECT keep_runs, keep_days, updated_at FROM project_artifact_retention WHERE project_id = ?`, projectID).
		Scan(&r.KeepRuns, &r.KeepDays, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return r, false, nil
	}
	if err != nil {
		return r, false, fmt.Errorf("store: get project artifact retention: %w", err)
	}
	r.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return r, true, nil
}

// DeleteProjectArtifactRetention drops a project's own limits so the global defaults apply again.
func (db *DB) DeleteProjectArtifactRetention(ctx context.Context, projectID string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM project_artifact_retention WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("store: delete project artifact retention: %w", err)
	}
	return nil
}

// ListProjectArtifactRetention returns every project's own limits keyed by project id.
func (db *DB) ListProjectArtifactRetention(ctx context.Context) (map[string]ProjectArtifactRetention, error) {
	rows, err := db.QueryContext(ctx, `SELECT project_id, keep_runs, keep_days FROM project_artifact_retention`)
	if err != nil {
		return nil, fmt.Errorf("store: list project artifact retention: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]ProjectArtifactRetention{}
	for rows.Next() {
		var r ProjectArtifactRetention
		if err := rows.Scan(&r.ProjectID, &r.KeepRuns, &r.KeepDays); err != nil {
			return nil, fmt.Errorf("store: scan project artifact retention: %w", err)
		}
		out[r.ProjectID] = r
	}
	return out, rows.Err()
}

// RetainableArtifact is a pipeline artifact with the project of its run's app, for retention planning.
type RetainableArtifact struct {
	ID          string
	RunID       string
	ProjectID   string
	StoragePath string
	SizeBytes   int64
	CreatedAt   time.Time
}

// ListRetainableArtifacts returns every artifact newest first with its project ("" when the app has none).
func (db *DB) ListRetainableArtifacts(ctx context.Context) ([]RetainableArtifact, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT a.id, a.run_id, COALESCE(d.project_id, ''), a.storage_path, a.size_bytes, a.created_at
		FROM pipeline_artifacts a
		JOIN pipeline_runs r ON r.id = a.run_id
		LEFT JOIN desired_services d ON d.name = r.app_name
		ORDER BY a.created_at DESC, a.id`)
	if err != nil {
		return nil, fmt.Errorf("store: list retainable artifacts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RetainableArtifact
	for rows.Next() {
		var a RetainableArtifact
		var created string
		if err := rows.Scan(&a.ID, &a.RunID, &a.ProjectID, &a.StoragePath, &a.SizeBytes, &created); err != nil {
			return nil, fmt.Errorf("store: scan retainable artifact: %w", err)
		}
		if a.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, fmt.Errorf("store: parse artifact created_at: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
