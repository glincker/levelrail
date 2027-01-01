package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrProjectNotFound is returned by GetProject and DeleteProject when id
// doesn't match any row.
var ErrProjectNotFound = errors.New("store: project not found")

// GlobalProjectID is the reserved project that owns the instance-wide
// environments (migration 0375). It is never listed as a project and never
// deletable, since deleting it would cascade away every global environment.
const GlobalProjectID = "proj_global"

// ErrReservedProject is returned when a caller tries to delete GlobalProjectID.
var ErrReservedProject = errors.New("store: the global project is reserved")

// Project is a lightweight, non-auth organizational grouping (see
// migrations/0022_projects.sql's own comment for the "why" and its
// explicit boundary against the deferred teams/RBAC work): a name an
// app or database can optionally be filed under, nothing more. There is
// no owner, no member list, no permission of any kind attached to a
// project; the single admin user sees every project exactly the way it
// already sees every app and database.
type Project struct {
	ID        string
	Name      string
	CreatedAt string
	OrgID     string
}

// SaveProject inserts a new project row. IDs are minted by the caller
// (internal/api's randomProjectID), the same "generate before the
// INSERT" pattern SaveBackupTarget already establishes, and this is
// insert-only, never an upsert: a project's name is a pure label with
// no addressing role (migrations/0022_projects.sql's own comment on why
// it isn't UNIQUE), so there is no legitimate "same id, replace
// contents" case the way SaveDesiredService's full-replace semantics
// exist for.
func (db *DB) SaveProject(ctx context.Context, p Project) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO projects (id, name, created_at)
		VALUES (?, ?, ?)
	`, p.ID, p.Name, p.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: save project %q: %w", p.ID, err)
	}
	return nil
}

// RenameProject sets a project's display name. The global project keeps its name.
func (db *DB) RenameProject(ctx context.Context, id, name string) error {
	if id == GlobalProjectID {
		return ErrReservedProject
	}
	res, err := db.ExecContext(ctx, `UPDATE projects SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return fmt.Errorf("store: rename project %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: rename project %q: %w", id, err)
	}
	if n == 0 {
		return ErrProjectNotFound
	}
	return nil
}

// GetProject returns the project with this ID, or ErrProjectNotFound.
func (db *DB) GetProject(ctx context.Context, id string) (Project, error) {
	var (
		p     Project
		orgID sql.NullString
	)
	err := db.QueryRowContext(ctx, `
		SELECT id, name, created_at, org_id
		FROM projects
		WHERE id = ?
	`, id).Scan(&p.ID, &p.Name, &p.CreatedAt, &orgID)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrProjectNotFound
	}
	if err != nil {
		return Project{}, fmt.Errorf("store: get project %q: %w", id, err)
	}
	p.OrgID = orgID.String
	return p, nil
}

// ListProjects returns every project, oldest first, the same creation-
// order convention ListBackupTargets already uses for the same reason:
// it's the order a settings-style listing page wants, and there is no
// other field (like an app/database's name) a caller would obviously
// want to sort by instead.
func (db *DB) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT id, name, created_at, org_id
		FROM projects
		WHERE id != ?
		ORDER BY created_at
	`, GlobalProjectID)
	if err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []Project
	for rows.Next() {
		var (
			p     Project
			orgID sql.NullString
		)
		if err := rows.Scan(&p.ID, &p.Name, &p.CreatedAt, &orgID); err != nil {
			return nil, fmt.Errorf("store: scan project row: %w", err)
		}
		p.OrgID = orgID.String
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate project rows: %w", err)
	}
	return out, nil
}

// DeleteProject removes a project row. Unlike DeleteBackupTarget (which
// relies on foreign key enforcement to *reject* a delete while
// backup_history still references the target), desired_services.
// project_id and desired_databases.project_id are declared
// "REFERENCES projects(id) ON DELETE SET NULL"
// (migrations/0022_projects.sql), so this delete always succeeds and
// every app/database that belonged to this project is left in place,
// simply project-less again (project_id reverts to NULL), the same
// real, valid, permanent state an app/database that was never assigned
// to a project is already in. There is deliberately no cascade here:
// a project is an organizational label, not a lifecycle owner, so
// deleting the label must never delete the real resources it labeled.
// Returns ErrProjectNotFound if id doesn't exist.
func (db *DB) DeleteProject(ctx context.Context, id string) error {
	if id == GlobalProjectID {
		return ErrReservedProject
	}
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: delete project %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	// Read first: the project's environments go by foreign key cascade, their secrets do not.
	envIDs, err := projectEnvironmentIDs(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("store: delete project %q: %w", id, err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete project %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete project %q: %w", id, err)
	}
	if n == 0 {
		return ErrProjectNotFound
	}
	if err := deleteServiceSecretsTx(ctx, tx, ProjectEnvSecretsKey(id)); err != nil {
		return err
	}
	for _, envID := range envIDs {
		if err := deleteServiceSecretsTx(ctx, tx, EnvironmentEnvSecretsKey(envID)); err != nil {
			return err
		}
	}
	// Runs, jobs and logs go with their pipeline by foreign key cascade.
	if _, err := tx.ExecContext(ctx, `DELETE FROM pipelines WHERE scope = ? AND project_id = ?`, PipelineScopeProject, id); err != nil {
		return fmt.Errorf("store: delete project %q pipelines: %w", id, err)
	}
	for _, q := range []string{
		`DELETE FROM project_drill_items WHERE drill_id IN (SELECT id FROM project_drills WHERE project_id = ?)`,
		`DELETE FROM project_drills WHERE project_id = ?`,
		`DELETE FROM project_drill_schedules WHERE project_id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return fmt.Errorf("store: delete project %q drills: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete project %q: %w", id, err)
	}
	passed()
	return nil
}

func projectEnvironmentIDs(ctx context.Context, tx *sql.Tx, projectID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM environments WHERE project_id = ?`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list environments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan environment: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
