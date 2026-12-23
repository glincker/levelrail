package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

var (
	// ErrExternalAppNotFound is returned when no external app has the name.
	ErrExternalAppNotFound = errors.New("store: external app not found")
	// ErrExternalAppExists is returned when the name already stands for other containers.
	ErrExternalAppExists = errors.New("store: an external app with this name points at other containers")
)

// ExternalApp is a stack another tool runs. ComposeProject names the whole project,
// ContainerName a single container outside compose; exactly one is set.
type ExternalApp struct {
	Name           string
	ComposeProject string
	ContainerName  string
	ProjectID      string
	// Record is the JSON snapshot taken when the stack was claimed.
	Record    string
	CreatedAt string
	UpdatedAt string
}

const externalAppColumns = `name, compose_project, container_name, COALESCE(project_id, ''), record, created_at, updated_at`

func scanExternalApp(scan func(...any) error) (ExternalApp, error) {
	var a ExternalApp
	err := scan(&a.Name, &a.ComposeProject, &a.ContainerName, &a.ProjectID, &a.Record, &a.CreatedAt, &a.UpdatedAt)
	return a, err
}

// PutExternalApp records a claimed stack. Claiming it again refreshes the snapshot and keeps its project.
func (db *DB) PutExternalApp(ctx context.Context, a ExternalApp) error {
	res, err := db.ExecContext(ctx, `
		INSERT INTO external_apps (name, compose_project, container_name, record, created_at, updated_at)
		VALUES (?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		ON CONFLICT (name) DO UPDATE SET record = excluded.record, updated_at = excluded.updated_at
		WHERE compose_project = excluded.compose_project AND container_name = excluded.container_name`,
		a.Name, a.ComposeProject, a.ContainerName, a.Record)
	if err != nil {
		return fmt.Errorf("store: put external app: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: put external app: %w", err)
	}
	if n == 0 {
		return ErrExternalAppExists
	}
	return nil
}

// GetExternalApp returns one external app.
func (db *DB) GetExternalApp(ctx context.Context, name string) (ExternalApp, error) {
	a, err := scanExternalApp(db.reader().QueryRowContext(ctx, `SELECT `+externalAppColumns+` FROM external_apps WHERE name = ?`, name).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return ExternalApp{}, ErrExternalAppNotFound
	}
	if err != nil {
		return ExternalApp{}, fmt.Errorf("store: get external app: %w", err)
	}
	return a, nil
}

// ListExternalApps returns every external app by name.
func (db *DB) ListExternalApps(ctx context.Context) ([]ExternalApp, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT `+externalAppColumns+` FROM external_apps ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list external apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ExternalApp
	for rows.Next() {
		a, err := scanExternalApp(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan external app: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SetExternalAppProject files an external app under a project; empty takes it out.
func (db *DB) SetExternalAppProject(ctx context.Context, name, projectID string) error {
	res, err := db.ExecContext(ctx, `UPDATE external_apps SET project_id = NULLIF(?, ''), updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE name = ?`, projectID, name)
	return externalAppChanged("set project of", res, err)
}

// DeleteExternalApp forgets an external app. Its containers are not known to the store and stay.
func (db *DB) DeleteExternalApp(ctx context.Context, name string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM external_apps WHERE name = ?`, name)
	return externalAppChanged("delete", res, err)
}

func externalAppChanged(op string, res sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("store: %s external app: %w", op, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: %s external app: %w", op, err)
	}
	if n == 0 {
		return ErrExternalAppNotFound
	}
	return nil
}
