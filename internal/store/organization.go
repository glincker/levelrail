package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrOrganizationNotFound is returned by GetOrganization and
// DeleteOrganization when id doesn't match any row.
var ErrOrganizationNotFound = errors.New("store: organization not found")

// Organization groups projects (migrations/0054, mirroring Project's own
// opaque-id, no-auth-attached shape). Deleting an organization leaves
// its projects in place, org-less again (ON DELETE SET NULL).
type Organization struct {
	ID           string
	Name         string
	CreatedAt    string
	Slug         string
	Description  string
	AvatarSHA    string
	UpdatedAt    string
	Banner       string
	Accent       string
	BannerSHA    string
	ProjectCount int
	AppCount     int
	MemberCount  int
}

const organizationColumns = `id, name, created_at, COALESCE(slug, ''), description, avatar_sha, updated_at, banner, accent, banner_sha,
	(SELECT COUNT(*) FROM projects p WHERE p.org_id = organizations.id),
	(SELECT COUNT(*) FROM desired_services s JOIN projects p ON p.id = s.project_id WHERE p.org_id = organizations.id AND s.parent_service = ''),
	(SELECT COUNT(*) FROM team_members m WHERE m.team_id = organizations.id)`

func scanOrganization(scan func(...any) error) (Organization, error) {
	var o Organization
	err := scan(&o.ID, &o.Name, &o.CreatedAt, &o.Slug, &o.Description, &o.AvatarSHA, &o.UpdatedAt, &o.Banner, &o.Accent, &o.BannerSHA, &o.ProjectCount, &o.AppCount, &o.MemberCount)
	return o, err
}

// SaveOrganization inserts a new organization row, insert-only like
// SaveProject.
func (db *DB) SaveOrganization(ctx context.Context, o Organization) error {
	banner, accent := orgDesignOrDefault(o.Banner, o.Accent)
	_, err := db.ExecContext(ctx, `
		INSERT INTO organizations (id, name, created_at, banner, accent)
		VALUES (?, ?, ?, ?, ?)
	`, o.ID, o.Name, o.CreatedAt, banner, accent)
	if err != nil {
		return fmt.Errorf("store: save organization %q: %w", o.ID, err)
	}
	return nil
}

// GetOrganization returns the organization with this ID, or
// ErrOrganizationNotFound.
func (db *DB) GetOrganization(ctx context.Context, id string) (Organization, error) {
	o, err := scanOrganization(db.QueryRowContext(ctx, `
		SELECT `+organizationColumns+`
		FROM organizations
		WHERE id = ?
	`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return Organization{}, ErrOrganizationNotFound
	}
	if err != nil {
		return Organization{}, fmt.Errorf("store: get organization %q: %w", id, err)
	}
	return o, nil
}

// ListOrganizations returns every organization, oldest first.
func (db *DB) ListOrganizations(ctx context.Context) ([]Organization, error) {
	rows, err := db.reader().QueryContext(ctx, `
		SELECT `+organizationColumns+`
		FROM organizations
		ORDER BY created_at
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list organizations: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	var out []Organization
	for rows.Next() {
		o, err := scanOrganization(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan organization row: %w", err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate organization rows: %w", err)
	}
	return out, nil
}

// DeleteOrganization removes an organization row. projects.org_id is
// ON DELETE SET NULL (migrations/0054), so every project in this
// organization is left running, simply org-less again.
func (db *DB) DeleteOrganization(ctx context.Context, id string) error {
	tx, passed, err := db.beginGuarded(ctx)
	if err != nil {
		return fmt.Errorf("store: delete organization %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()
	// Read inside the transaction: the membership rows cascade, their derived abilities do not.
	members, err := teamMemberIDs(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("store: delete organization %q: %w", id, err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM organizations WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete organization %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete organization %q: %w", id, err)
	}
	if n == 0 {
		return ErrOrganizationNotFound
	}
	if err := deleteServiceSecretsTx(ctx, tx, OrganizationEnvSecretsKey(id)); err != nil {
		return err
	}
	if err := forgetBindingTarget(ctx, tx, BindingTargetOrg, id); err != nil {
		return fmt.Errorf("store: delete organization %q: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete organization %q: %w", id, err)
	}
	passed()
	// The team is gone and a retry cannot repair this, so a dropped request must not stop it.
	after := context.WithoutCancel(ctx)
	var errs []error
	for _, userID := range members {
		errs = append(errs, db.untrackMappedMembership(after, id, userID), db.syncAbilitiesFromRoles(after, userID, false))
	}
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("store: delete organization %q: %w: %w", id, ErrMemberResync, err)
	}
	return nil
}

// ErrMemberResync means the team was deleted but some member abilities were not recomputed.
var ErrMemberResync = errors.New("resync members")

func teamMemberIDs(ctx context.Context, tx *sql.Tx, teamID string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT user_id FROM team_members WHERE team_id = ?`, teamID)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan member: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// RenameOrganization changes a team's display name.
func (db *DB) RenameOrganization(ctx context.Context, id, name string) error {
	res, err := db.ExecContext(ctx, `UPDATE organizations SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return fmt.Errorf("store: rename organization %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrOrganizationNotFound
	}
	return nil
}

// SetProjectOrganization assigns or clears (orgID == "") a project's
// organization. Returns ErrProjectNotFound if the project doesn't exist.
func (db *DB) SetProjectOrganization(ctx context.Context, projectID, orgID string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE projects SET org_id = ? WHERE id = ?
	`, sql.NullString{String: orgID, Valid: orgID != ""}, projectID)
	if err != nil {
		return fmt.Errorf("store: set project %q organization: %w", projectID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: set project %q organization: %w", projectID, err)
	}
	if n == 0 {
		return ErrProjectNotFound
	}
	return nil
}
