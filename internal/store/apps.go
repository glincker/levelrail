package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrAppNotFound is returned by GetApp, GetAppByName, and DeleteApp when
// no row matches.
var ErrAppNotFound = errors.New("store: app not found")

// App is stage 1 of multi-service apps (migrations/0039_apps.sql): a
// named owner that zero or more store.DesiredService rows can belong to
// via their AppID field. ProjectID mirrors DesiredService.ProjectID:
// empty string means no project, not merely "unset".
type App struct {
	ID        string
	Name      string
	ProjectID string
	CreatedAt string
	UpdatedAt string
}

// SaveApp creates or fully replaces an app row, keyed by ID. Matches
// SaveDesiredService's full-record-replace semantics, not
// SaveProject's insert-only ones: like a service, an app has an
// UpdatedAt an ordinary edit is expected to move forward.
func (db *DB) SaveApp(ctx context.Context, a App) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO apps (id, name, project_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			name = excluded.name,
			project_id = excluded.project_id,
			updated_at = excluded.updated_at
	`, a.ID, a.Name, sql.NullString{String: a.ProjectID, Valid: a.ProjectID != ""}, a.CreatedAt, a.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: save app %q: %w", a.ID, err)
	}
	return nil
}

// CreateAppIfAbsent inserts the app and leaves an existing row untouched, so
// two concurrent creators cannot overwrite each other's project.
func (db *DB) CreateAppIfAbsent(ctx context.Context, a App) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO apps (id, name, project_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING
	`, a.ID, a.Name, sql.NullString{String: a.ProjectID, Valid: a.ProjectID != ""}, a.CreatedAt, a.UpdatedAt)
	if err != nil {
		return fmt.Errorf("store: create app %q: %w", a.ID, err)
	}
	return nil
}

// ClaimApp stamps a project on an app that has none. Only one concurrent
// claimant changes the row; callers re-read to see who won. A group that holds a static
// site is in use even with no service, so it is never claimed.
func (db *DB) ClaimApp(ctx context.Context, id, projectID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: claim app %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	// The write goes first so the check below runs under the write lock.
	_, err = tx.ExecContext(ctx, `
		UPDATE apps SET project_id = ?, updated_at = ?
		WHERE id = ? AND (project_id IS NULL OR project_id = '')
	`, projectID, time.Now().UTC().Format(time.RFC3339Nano), id)
	if err != nil {
		return fmt.Errorf("store: claim app %q: %w", id, err)
	}
	if held, err := groupHoldsStaticSite(ctx, tx, id); err != nil {
		return fmt.Errorf("store: claim app %q: %w", id, err)
	} else if held {
		return nil
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: claim app %q: commit: %w", id, err)
	}
	return nil
}

// appMemberFilter selects an app's member services: retained deploy copies share the app but are not members.
const appMemberFilter = `app_id = ? AND name NOT IN (SELECT service_name FROM deploy_urls UNION ALL SELECT service_name FROM deploy_candidates)`

// syncAppProject files an app group under the project all its members share, or under none when they
// differ. Static sites are authorized by it once no member is left. A memberless app is unchanged.
func syncAppProject(ctx context.Context, tx *sql.Tx, appID string) error {
	if appID == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE apps SET updated_at = ?, project_id = (
			SELECT CASE WHEN COUNT(DISTINCT COALESCE(project_id, '')) = 1 THEN NULLIF(MAX(COALESCE(project_id, '')), '') END
			FROM desired_services WHERE `+appMemberFilter+`)
		WHERE id = ? AND EXISTS (SELECT 1 FROM desired_services WHERE `+appMemberFilter+`)
	`, time.Now().UTC().Format(time.RFC3339Nano), appID, appID, appID)
	if err != nil {
		return fmt.Errorf("sync project of app %q: %w", appID, err)
	}
	return nil
}

// syncProjectOfLastMember is syncAppProject for a service about to be deleted: when it is the last
// member, the group keeps that service's current project. It must run before the row goes. A row with no
// project says nothing about the group: retained copies and fan-out services never record one.
func syncProjectOfLastMember(ctx context.Context, tx *sql.Tx, name string) error {
	var appID, projectID string
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(app_id, ''), COALESCE(project_id, '') FROM desired_services WHERE name = ?`, name).Scan(&appID, &projectID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (appID == "" || projectID == "")) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("app of %q: %w", name, err)
	}
	var others int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM desired_services WHERE `+appMemberFilter+` AND name <> ?`, appID, name).Scan(&others); err != nil {
		return fmt.Errorf("members of app %q: %w", appID, err)
	}
	if others > 0 {
		return nil
	}
	return syncAppProject(ctx, tx, appID)
}

// GetApp returns the app with this ID, or ErrAppNotFound.
func (db *DB) GetApp(ctx context.Context, id string) (App, error) {
	return scanApp(db.QueryRowContext(ctx, `
		SELECT id, name, project_id, created_at, updated_at
		FROM apps
		WHERE id = ?
	`, id))
}

// GetAppByName returns the app with this name, or ErrAppNotFound. A
// separate method from GetApp rather than one "id or name" lookup:
// id and name are different columns with different uniqueness
// guarantees (id is the primary key, name has its own UNIQUE
// constraint), so which one a caller has is always known at the call
// site, the same way GetProject (by id) and GetDesiredService (by
// name) are already two distinct methods rather than one overloaded
// one.
func (db *DB) GetAppByName(ctx context.Context, name string) (App, error) {
	return scanApp(db.reader().QueryRowContext(ctx, `
		SELECT id, name, project_id, created_at, updated_at
		FROM apps
		WHERE name = ?
	`, name))
}

func scanApp(row *sql.Row) (App, error) {
	var a App
	var projectID sql.NullString
	err := row.Scan(&a.ID, &a.Name, &projectID, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, ErrAppNotFound
	}
	if err != nil {
		return App{}, fmt.Errorf("store: scan app: %w", err)
	}
	a.ProjectID = projectID.String
	return a, nil
}

// ListApps returns every app, ordered by name, the same "predictable
// listing order" convention ListDesiredServices already uses.
func (db *DB) ListApps(ctx context.Context) ([]App, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT id, name, project_id, created_at, updated_at
		FROM apps
		ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list apps: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []App
	for rows.Next() {
		var a App
		var projectID sql.NullString
		if err := rows.Scan(&a.ID, &a.Name, &projectID, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan app row: %w", err)
		}
		a.ProjectID = projectID.String
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate app rows: %w", err)
	}
	return out, nil
}

// DeleteApp removes an app row. desired_services.app_id is
// "REFERENCES apps(id) ON DELETE CASCADE" (migrations/0039_apps.sql),
// so every service belonging to this app is deleted along with it,
// unlike DeleteProject's ON DELETE SET NULL: an app owns its services'
// lifecycle, a project is only a label. Returns ErrAppNotFound if id
// doesn't exist.
func (db *DB) DeleteApp(ctx context.Context, id string) error {
	n, err := db.deleteAppRow(ctx, `DELETE FROM apps WHERE id = ?`, id, nil, id)
	if err != nil {
		return fmt.Errorf("store: delete app %q: %w", id, err)
	}
	if n == 0 {
		return ErrAppNotFound
	}
	return nil
}

// DeleteAppIfOrphaned drops the app row only when no service references it and it holds no static site,
// in one transaction so a concurrent create cannot link between check and delete
// (the FK cascade would otherwise delete the new service). Reports whether a row was removed.
func (db *DB) DeleteAppIfOrphaned(ctx context.Context, id string) (bool, error) {
	n, err := db.deleteAppRow(ctx, `DELETE FROM apps WHERE id = ? AND NOT EXISTS (SELECT 1 FROM desired_services WHERE app_id = ?)`, id, groupHoldsStaticSite, id, id)
	if err != nil {
		return false, fmt.Errorf("store: delete orphaned app %q: %w", id, err)
	}
	return n > 0, nil
}

// deleteAppRow runs an apps delete and, when a row went, drops the history keyed by its id,
// so a later app of the same name does not show it. A non-nil keep that answers true keeps the app.
func (db *DB) deleteAppRow(ctx context.Context, query, id string, keep func(context.Context, *sql.Tx, string) (bool, error), args ...any) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	// Runs first: the cascade removes the services these rows are found through.
	if _, err := tx.ExecContext(ctx, `DELETE FROM advisor_auto_apply WHERE app_name IN (SELECT name FROM desired_services WHERE app_id = ?)`, id); err != nil {
		return 0, fmt.Errorf("advisor auto apply: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM squeeze_limits WHERE app_name IN (SELECT name FROM desired_services WHERE app_id = ?)`, id); err != nil {
		return 0, fmt.Errorf("squeeze limit: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM wake_ahead_wakes WHERE service_name IN (SELECT name FROM desired_services WHERE app_id = ?)`, id); err != nil {
		return 0, fmt.Errorf("wake ahead wakes: %w", err)
	}
	if keep != nil {
		if held, err := keep(ctx, tx, id); err != nil || held {
			return 0, err
		}
	}
	if err := dropAppGroupSettings(ctx, tx, id); err != nil {
		return 0, err
	}
	// Also before the cascade: a later app of the same names must not own these backups.
	if err := releaseAppGroupInstances(ctx, tx, id); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		// The app stays, so the rollback keeps what its remaining services own.
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM template_upgrade_runs WHERE app_id = ?`, id); err != nil {
		return 0, fmt.Errorf("template upgrade runs: %w", err)
	}
	return n, tx.Commit()
}

// releaseAppGroupInstances releases the instance of every service of an app.
func releaseAppGroupInstances(ctx context.Context, tx *sql.Tx, appID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM desired_services WHERE app_id = ?`, appID)
	if err != nil {
		return fmt.Errorf("list app services: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return fmt.Errorf("list app services: %w", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("list app services: %w", err)
	}
	for _, n := range names {
		if err := releaseServiceInstance(ctx, tx, n); err != nil {
			return err
		}
	}
	return nil
}

// ListServicesByApp returns every service belonging to appID, ordered
// by name. This is the read side of stage 1 multi-service apps: an
// app's member services, for a group-status rollup or a detail view.
// Retained deploy copies share the AppID but are not members, so they are skipped.
func (db *DB) ListServicesByApp(ctx context.Context, appID string) ([]DesiredService, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+desiredServiceColumns+`
		FROM desired_services
		WHERE `+appMemberFilter+`
		ORDER BY name
	`, appID)
	if err != nil {
		return nil, fmt.Errorf("store: list services for app %q: %w", appID, err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []DesiredService
	for rows.Next() {
		svc, err := scanDesiredService(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan desired service row: %w", err)
		}
		out = append(out, *svc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate desired service rows: %w", err)
	}
	return out, nil
}
