package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Project drill and item states.
const (
	ProjectDrillRunning     = "running"
	ProjectDrillPassed      = "passed"
	ProjectDrillFailed      = "failed"
	ProjectDrillCancelled   = "cancelled"
	ProjectDrillInterrupted = "interrupted"

	DrillItemWaiting   = "waiting"
	DrillItemRunning   = "running"
	DrillItemProven    = "proven"
	DrillItemFailed    = "failed"
	DrillItemNotProven = "not_proven"
)

var (
	// ErrProjectDrillNotFound is returned for an unknown drill.
	ErrProjectDrillNotFound = errors.New("store: project drill not found")
	// ErrProjectDrillRunning is returned when another drill holds the server.
	ErrProjectDrillRunning = errors.New("store: a project drill is already running")
)

// ProjectDrill is one run over a project, with its items.
type ProjectDrill struct {
	ID         string
	ProjectID  string
	Status     string
	Trigger    string
	StartedBy  string
	StartedAt  string
	FinishedAt string
	Items      []ProjectDrillItem
}

// ProjectDrillItem is one app, database or volume of a drill. A nil time is unknown, not zero.
type ProjectDrillItem struct {
	Seq        int
	Kind       string
	Name       string
	Method     string
	State      string
	ReasonCode string
	RunID      string
	RestoreMS  *int64
	StartMS    *int64
	BackupAt   string
}

// ProjectDrillSchedule is the saved cadence of one project and whose access it runs with.
type ProjectDrillSchedule struct {
	ProjectID     string
	EveryHours    int
	PrincipalType string
	PrincipalID   string
	UpdatedAt     string
	LastError     string
}

// CreateProjectDrill saves a new running drill and trims the project's history to keep.
func (db *DB) CreateProjectDrill(ctx context.Context, d ProjectDrill, keep int) error {
	// ref: 692d3fe28743
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: create project drill: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var running int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_drills WHERE status = ?`, ProjectDrillRunning).Scan(&running); err != nil {
		return fmt.Errorf("store: create project drill: %w", err)
	}
	if running > 0 {
		return ErrProjectDrillRunning
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_drills (id, project_id, status, trigger_kind, started_by, started_at) VALUES (?, ?, ?, ?, ?, ?)`,
		d.ID, d.ProjectID, ProjectDrillRunning, d.Trigger, d.StartedBy, d.StartedAt); err != nil {
		return fmt.Errorf("store: create project drill: %w", err)
	}
	for _, it := range d.Items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO project_drill_items (drill_id, seq, kind, name, method, state, reason_code, backup_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			d.ID, it.Seq, it.Kind, it.Name, it.Method, it.State, it.ReasonCode, it.BackupAt); err != nil {
			return fmt.Errorf("store: create project drill item: %w", err)
		}
	}
	if keep > 0 {
		const old = `SELECT id FROM project_drills WHERE project_id = ? AND status != 'running' ORDER BY started_at DESC, rowid DESC LIMIT -1 OFFSET ?`
		for _, q := range []string{`DELETE FROM project_drill_items WHERE drill_id IN (` + old + `)`, `DELETE FROM project_drills WHERE id IN (` + old + `)`} {
			if _, err := tx.ExecContext(ctx, q, d.ProjectID, keep); err != nil {
				return fmt.Errorf("store: trim project drills: %w", err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: create project drill: %w", err)
	}
	return nil
}

// UpdateProjectDrillItem saves the state of one item.
func (db *DB) UpdateProjectDrillItem(ctx context.Context, drillID string, it ProjectDrillItem) error {
	if _, err := db.ExecContext(ctx, `UPDATE project_drill_items SET state = ?, reason_code = ?, run_id = ?, restore_ms = ?, start_ms = ?, backup_at = ? WHERE drill_id = ? AND seq = ?`,
		it.State, it.ReasonCode, it.RunID, it.RestoreMS, it.StartMS, it.BackupAt, drillID, it.Seq); err != nil {
		return fmt.Errorf("store: update project drill item: %w", err)
	}
	return nil
}

// FinishProjectDrill closes a running drill; unfinished items become not proven for reason.
func (db *DB) FinishProjectDrill(ctx context.Context, id, status, reason, at string) error {
	if _, err := db.ExecContext(ctx, `UPDATE project_drill_items SET state = ?, reason_code = ? WHERE drill_id = ? AND state IN (?, ?)`,
		DrillItemNotProven, reason, id, DrillItemWaiting, DrillItemRunning); err != nil {
		return fmt.Errorf("store: finish project drill items: %w", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE project_drills SET status = ?, finished_at = ? WHERE id = ? AND status = ?`,
		status, at, id, ProjectDrillRunning); err != nil {
		return fmt.Errorf("store: finish project drill: %w", err)
	}
	return nil
}

// InterruptProjectDrills closes drills a stopped control plane left running.
func (db *DB) InterruptProjectDrills(ctx context.Context, at string) error {
	rows, err := db.queryProjectDrills(ctx, `WHERE status = ?`, ProjectDrillRunning)
	if err != nil {
		return err
	}
	for _, d := range rows {
		if err := db.FinishProjectDrill(ctx, d.ID, ProjectDrillInterrupted, "interrupted", at); err != nil {
			return err
		}
	}
	return nil
}

// ListProjectDrills returns a project's drills with their items, newest first.
func (db *DB) ListProjectDrills(ctx context.Context, projectID string, limit int) ([]ProjectDrill, error) {
	return db.queryProjectDrills(ctx, `WHERE project_id = ? ORDER BY started_at DESC, rowid DESC LIMIT ?`, projectID, limit)
}

// RunningProjectDrill returns the drill holding the server, if any.
func (db *DB) RunningProjectDrill(ctx context.Context) (ProjectDrill, bool, error) {
	rows, err := db.queryProjectDrills(ctx, `WHERE status = ?`, ProjectDrillRunning)
	if err != nil || len(rows) == 0 {
		return ProjectDrill{}, false, err
	}
	return rows[0], true, nil
}

// GetProjectDrill returns one drill of a project.
func (db *DB) GetProjectDrill(ctx context.Context, projectID, id string) (ProjectDrill, error) {
	rows, err := db.queryProjectDrills(ctx, `WHERE project_id = ? AND id = ?`, projectID, id)
	if err != nil {
		return ProjectDrill{}, err
	}
	if len(rows) == 0 {
		return ProjectDrill{}, ErrProjectDrillNotFound
	}
	return rows[0], nil
}

func (db *DB) queryProjectDrills(ctx context.Context, where string, args ...any) ([]ProjectDrill, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, project_id, status, trigger_kind, started_by, started_at, finished_at FROM project_drills `+where, args...) //nolint:gosec // where is a constant of this file
	if err != nil {
		return nil, fmt.Errorf("store: list project drills: %w", err)
	}
	var out []ProjectDrill
	for rows.Next() {
		var d ProjectDrill
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.Status, &d.Trigger, &d.StartedBy, &d.StartedAt, &d.FinishedAt); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: scan project drill: %w", err)
		}
		out = append(out, d)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("store: list project drills: %w", err)
	}
	for i := range out {
		if out[i].Items, err = db.projectDrillItems(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (db *DB) projectDrillItems(ctx context.Context, id string) ([]ProjectDrillItem, error) {
	rows, err := db.QueryContext(ctx, `SELECT seq, kind, name, method, state, reason_code, run_id, restore_ms, start_ms, backup_at FROM project_drill_items WHERE drill_id = ? ORDER BY seq`, id)
	if err != nil {
		return nil, fmt.Errorf("store: list project drill items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProjectDrillItem
	for rows.Next() {
		var it ProjectDrillItem
		var restore, start sql.NullInt64
		if err := rows.Scan(&it.Seq, &it.Kind, &it.Name, &it.Method, &it.State, &it.ReasonCode, &it.RunID, &restore, &start, &it.BackupAt); err != nil {
			return nil, fmt.Errorf("store: scan project drill item: %w", err)
		}
		if restore.Valid {
			it.RestoreMS = &restore.Int64
		}
		if start.Valid {
			it.StartMS = &start.Int64
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// SetProjectDrillSchedule saves the cadence of one project.
func (db *DB) SetProjectDrillSchedule(ctx context.Context, s ProjectDrillSchedule) error {
	if _, err := db.ExecContext(ctx, `INSERT INTO project_drill_schedules (project_id, every_hours, principal_type, principal_id, updated_at, last_error) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET every_hours = excluded.every_hours, principal_type = excluded.principal_type,
		principal_id = excluded.principal_id, updated_at = excluded.updated_at, last_error = excluded.last_error`,
		s.ProjectID, s.EveryHours, s.PrincipalType, s.PrincipalID, s.UpdatedAt, s.LastError); err != nil {
		return fmt.Errorf("store: set project drill schedule: %w", err)
	}
	return nil
}

// UpdateProjectDrillSchedule saves s only while the row is still the one read at readAt, so a
// person's change made in between is kept.
func (db *DB) UpdateProjectDrillSchedule(ctx context.Context, s ProjectDrillSchedule, readAt string) error {
	if _, err := db.ExecContext(ctx, `UPDATE project_drill_schedules SET every_hours = ?, updated_at = ?, last_error = ? WHERE project_id = ? AND updated_at = ?`,
		s.EveryHours, s.UpdatedAt, s.LastError, s.ProjectID, readAt); err != nil {
		return fmt.Errorf("store: update project drill schedule: %w", err)
	}
	return nil
}

// ListProjectDrillSchedules returns every saved cadence.
func (db *DB) ListProjectDrillSchedules(ctx context.Context) ([]ProjectDrillSchedule, error) {
	rows, err := db.QueryContext(ctx, `SELECT project_id, every_hours, principal_type, principal_id, updated_at, last_error FROM project_drill_schedules ORDER BY project_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list project drill schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ProjectDrillSchedule
	for rows.Next() {
		var s ProjectDrillSchedule
		if err := rows.Scan(&s.ProjectID, &s.EveryHours, &s.PrincipalType, &s.PrincipalID, &s.UpdatedAt, &s.LastError); err != nil {
			return nil, fmt.Errorf("store: scan project drill schedule: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
