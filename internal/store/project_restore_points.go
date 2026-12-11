package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Statuses on a project restore point and its items. A point is ready only when every item succeeded.
const (
	RestorePointRunning   = "running"
	RestorePointReady     = "ready"
	RestorePointPartial   = "partial"
	RestorePointFailed    = "failed"
	RestorePointSucceeded = "succeeded"
)

// ErrProjectRestorePointNotFound is returned when no point matches the project and id.
var ErrProjectRestorePointNotFound = errors.New("store: project restore point not found")

// ProjectRestorePointItem is one app, database or volume captured by a point.
type ProjectRestorePointItem struct {
	PointID         string `json:"-"`
	Kind            string `json:"kind"`
	Name            string `json:"name"`
	Volume          string `json:"volume,omitempty"`
	DeployID        string `json:"deploy_id,omitempty"`
	BackupHistoryID string `json:"backup_id,omitempty"`
	Status          string `json:"status"`
	Error           string `json:"error,omitempty"`
	RestoreStatus   string `json:"restore_status,omitempty"`
	RestoreError    string `json:"restore_error,omitempty"`
}

// ProjectRestorePoint is the header row plus its items.
type ProjectRestorePoint struct {
	ID            string                    `json:"id"`
	ProjectID     string                    `json:"project_id"`
	Label         string                    `json:"label,omitempty"`
	Status        string                    `json:"status"`
	Error         string                    `json:"error,omitempty"`
	CreatedBy     string                    `json:"created_by,omitempty"`
	CreatedAt     string                    `json:"created_at"`
	RestoredAt    string                    `json:"restored_at,omitempty"`
	RestoreStatus string                    `json:"restore_status,omitempty"`
	RestoreError  string                    `json:"restore_error,omitempty"`
	Items         []ProjectRestorePointItem `json:"items"`
}

// CreateProjectRestorePoint inserts the header row.
func (db *DB) CreateProjectRestorePoint(ctx context.Context, p ProjectRestorePoint) error {
	// ref: 9a4cb39d2333
	_, err := db.ExecContext(ctx, `
		INSERT INTO project_restore_points (id, project_id, label, status, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, p.ID, p.ProjectID, p.Label, p.Status, p.CreatedBy, p.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: create project restore point %q: %w", p.ID, err)
	}
	return nil
}

// SaveProjectRestorePointItem upserts one item.
func (db *DB) SaveProjectRestorePointItem(ctx context.Context, it ProjectRestorePointItem) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO project_restore_point_items (point_id, kind, name, volume, deploy_id, backup_history_id, status, error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(point_id, kind, name, volume) DO UPDATE SET
			deploy_id = excluded.deploy_id, backup_history_id = excluded.backup_history_id,
			status = excluded.status, error = excluded.error
	`, it.PointID, it.Kind, it.Name, it.Volume, it.DeployID, it.BackupHistoryID, it.Status, it.Error)
	if err != nil {
		return fmt.Errorf("store: save project restore point item: %w", err)
	}
	return nil
}

// SetProjectRestorePointStatus records the create outcome.
func (db *DB) SetProjectRestorePointStatus(ctx context.Context, id, status, errMsg string) error {
	if _, err := db.ExecContext(ctx, `UPDATE project_restore_points SET status = ?, error = ? WHERE id = ?`, status, errMsg, id); err != nil {
		return fmt.Errorf("store: set project restore point status %q: %w", id, err)
	}
	return nil
}

// SetProjectRestorePointRestore records restore progress; restored_at is set on success.
func (db *DB) SetProjectRestorePointRestore(ctx context.Context, id, status, errMsg string) error {
	restoredAt := ""
	if status == RestorePointSucceeded {
		restoredAt = time.Now().UTC().Format(time.RFC3339)
	}
	if _, err := db.ExecContext(ctx, `
		UPDATE project_restore_points SET restore_status = ?, restore_error = ?, restored_at = CASE WHEN ? <> '' THEN ? ELSE restored_at END WHERE id = ?
	`, status, errMsg, restoredAt, restoredAt, id); err != nil {
		return fmt.Errorf("store: set project restore point restore %q: %w", id, err)
	}
	return nil
}

// SetProjectRestorePointItemRestore records restore progress on one item.
func (db *DB) SetProjectRestorePointItemRestore(ctx context.Context, it ProjectRestorePointItem) error {
	if _, err := db.ExecContext(ctx, `
		UPDATE project_restore_point_items SET restore_status = ?, restore_error = ?
		WHERE point_id = ? AND kind = ? AND name = ? AND volume = ?
	`, it.RestoreStatus, it.RestoreError, it.PointID, it.Kind, it.Name, it.Volume); err != nil {
		return fmt.Errorf("store: set project restore point item restore: %w", err)
	}
	return nil
}

func (db *DB) loadRestorePointItems(ctx context.Context, p *ProjectRestorePoint) error {
	rows, err := db.QueryContext(ctx, `
		SELECT kind, name, volume, deploy_id, backup_history_id, status, error, restore_status, restore_error
		FROM project_restore_point_items WHERE point_id = ? ORDER BY kind, name, volume
	`, p.ID)
	if err != nil {
		return fmt.Errorf("store: list project restore point items %q: %w", p.ID, err)
	}
	defer func() { _ = rows.Close() }()
	p.Items = []ProjectRestorePointItem{}
	for rows.Next() {
		it := ProjectRestorePointItem{PointID: p.ID}
		if err := rows.Scan(&it.Kind, &it.Name, &it.Volume, &it.DeployID, &it.BackupHistoryID, &it.Status, &it.Error, &it.RestoreStatus, &it.RestoreError); err != nil {
			return fmt.Errorf("store: scan project restore point item: %w", err)
		}
		p.Items = append(p.Items, it)
	}
	return rows.Err()
}

const restorePointCols = `id, project_id, label, status, error, created_by, created_at, restored_at, restore_status, restore_error`

func scanRestorePoint(sc interface{ Scan(...any) error }) (ProjectRestorePoint, error) {
	var p ProjectRestorePoint
	err := sc.Scan(&p.ID, &p.ProjectID, &p.Label, &p.Status, &p.Error, &p.CreatedBy, &p.CreatedAt, &p.RestoredAt, &p.RestoreStatus, &p.RestoreError)
	return p, err
}

// GetProjectRestorePoint loads one point, matching the project so a forged id from another project is not found.
func (db *DB) GetProjectRestorePoint(ctx context.Context, projectID, id string) (ProjectRestorePoint, error) {
	p, err := scanRestorePoint(db.QueryRowContext(ctx, `SELECT `+restorePointCols+` FROM project_restore_points WHERE id = ? AND project_id = ?`, id, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectRestorePoint{}, ErrProjectRestorePointNotFound
	}
	if err != nil {
		return ProjectRestorePoint{}, fmt.Errorf("store: get project restore point %q: %w", id, err)
	}
	if err := db.loadRestorePointItems(ctx, &p); err != nil {
		return ProjectRestorePoint{}, err
	}
	return p, nil
}

// ListProjectRestorePoints returns the project's points, newest first.
func (db *DB) ListProjectRestorePoints(ctx context.Context, projectID string) ([]ProjectRestorePoint, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+restorePointCols+` FROM project_restore_points WHERE project_id = ? ORDER BY created_at DESC, id DESC`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list project restore points: %w", err)
	}
	var out []ProjectRestorePoint
	for rows.Next() {
		p, err := scanRestorePoint(rows)
		if err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: scan project restore point: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	_ = rows.Close()
	for i := range out {
		if err := db.loadRestorePointItems(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// DeleteProjectRestorePoint removes the point and its items; the backups themselves are not touched here.
func (db *DB) DeleteProjectRestorePoint(ctx context.Context, projectID, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM project_restore_points WHERE id = ? AND project_id = ?`, id, projectID)
	if err != nil {
		return fmt.Errorf("store: delete project restore point %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrProjectRestorePointNotFound
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM project_restore_point_items WHERE point_id = ?`, id); err != nil {
		return fmt.Errorf("store: delete project restore point items %q: %w", id, err)
	}
	return nil
}

// FailInterruptedProjectRestorePoints marks create and restore runs left running by a restart as failed.
func (db *DB) FailInterruptedProjectRestorePoints(ctx context.Context) error {
	if _, err := db.ExecContext(ctx, `UPDATE project_restore_points SET status = 'failed', error = 'interrupted' WHERE status = 'running'`); err != nil {
		return fmt.Errorf("store: fail interrupted restore points: %w", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE project_restore_points SET restore_status = 'failed', restore_error = 'interrupted' WHERE restore_status = 'running'`); err != nil {
		return fmt.Errorf("store: fail interrupted restores: %w", err)
	}
	return nil
}
