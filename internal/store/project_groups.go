package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Project group errors.
var (
	ErrProjectGroupNotFound  = errors.New("store: project group not found")
	ErrProjectGroupNameTaken = errors.New("store: a group with that name already exists in the project")
	ErrProjectGroupLimit     = errors.New("store: the project has the most groups allowed")
	// ErrProjectGroupChanged means the members changed after the caller decided its plan, so it must re-read.
	ErrProjectGroupChanged = errors.New("store: project group members changed, retry")
)

// ProjectGroupMemberError names a member that is not an app or database of the project.
type ProjectGroupMemberError struct{ Kind, Name string }

func (e *ProjectGroupMemberError) Error() string {
	// ref: 7d6056b12da3
	return fmt.Sprintf("store: %s %q is not in this project", e.Kind, e.Name)
}

// Member kinds a project group holds.
const (
	ProjectGroupKindApp      = "app"
	ProjectGroupKindDatabase = "database"
)

// ProjectGroupMember is one app or database filed in a group.
type ProjectGroupMember struct {
	Kind     string
	Name     string
	Position int
}

// ProjectGroup is a named, ordered folder of apps and databases inside one project.
type ProjectGroup struct {
	ID        string
	ProjectID string
	Name      string
	Position  int
	CreatedAt string
	UpdatedAt string
	Members   []ProjectGroupMember
}

// liveMemberSQL keeps only members whose resource still sits in the group's project, so stale rows never show.
const liveMemberSQL = `((project_group_members.resource_kind = 'app' AND EXISTS (SELECT 1 FROM desired_services s
		WHERE s.name = project_group_members.resource_name AND s.project_id = project_group_members.project_id))
	OR (project_group_members.resource_kind = 'database' AND EXISTS (SELECT 1 FROM desired_databases d
		WHERE d.name = project_group_members.resource_name AND d.project_id = project_group_members.project_id)))`

// forgetProjectGroupMember drops a deleted resource's group rows, so a new one of the same name starts ungrouped.
func forgetProjectGroupMember(ctx context.Context, tx *sql.Tx, kind, name string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_group_members WHERE resource_kind = ? AND resource_name = ?`, kind, name); err != nil {
		return fmt.Errorf("forget project group member: %w", err)
	}
	return nil
}

type projectGroupQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// ListProjectGroups returns the project's groups in order, each with its live members in order.
func (db *DB) ListProjectGroups(ctx context.Context, projectID string) ([]ProjectGroup, error) {
	return listProjectGroups(ctx, db, projectID)
}

func listProjectGroups(ctx context.Context, q projectGroupQueryer, projectID string) ([]ProjectGroup, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, project_id, name, position, created_at, updated_at
		FROM project_groups WHERE project_id = ? ORDER BY position, name`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list project groups %q: %w", projectID, err)
	}
	var out []ProjectGroup
	idx := map[string]int{}
	for rows.Next() {
		var g ProjectGroup
		if err := rows.Scan(&g.ID, &g.ProjectID, &g.Name, &g.Position, &g.CreatedAt, &g.UpdatedAt); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: scan project group: %w", err)
		}
		g.Members = []ProjectGroupMember{}
		idx[g.ID] = len(out)
		out = append(out, g)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("store: list project groups %q: %w", projectID, err)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list project groups %q: %w", projectID, err)
	}
	mrows, err := q.QueryContext(ctx, `
		SELECT group_id, resource_kind, resource_name, position
		FROM project_group_members
		WHERE project_id = ? AND `+liveMemberSQL+`
		ORDER BY group_id, position, resource_kind, resource_name`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list project group members %q: %w", projectID, err)
	}
	defer func() { _ = mrows.Close() }()
	for mrows.Next() {
		var gid string
		var m ProjectGroupMember
		if err := mrows.Scan(&gid, &m.Kind, &m.Name, &m.Position); err != nil {
			return nil, fmt.Errorf("store: scan project group member: %w", err)
		}
		if i, ok := idx[gid]; ok {
			out[i].Members = append(out[i].Members, m)
		}
	}
	if err := mrows.Err(); err != nil {
		return nil, fmt.Errorf("store: list project group members %q: %w", projectID, err)
	}
	return out, nil
}

// GetProjectGroup returns one group of the project with its live members, or ErrProjectGroupNotFound.
func (db *DB) GetProjectGroup(ctx context.Context, projectID, groupID string) (ProjectGroup, error) {
	return getProjectGroup(ctx, db, projectID, groupID)
}

func getProjectGroup(ctx context.Context, q projectGroupQueryer, projectID, groupID string) (ProjectGroup, error) {
	all, err := listProjectGroups(ctx, q, projectID)
	if err != nil {
		return ProjectGroup{}, err
	}
	for _, g := range all {
		if g.ID == groupID {
			return g, nil
		}
	}
	return ProjectGroup{}, ErrProjectGroupNotFound
}

// pruneStaleMembers drops members whose resource left the project, then renumbers every group densely.
func pruneStaleMembers(ctx context.Context, tx *sql.Tx, projectID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_group_members WHERE project_id = ? AND NOT `+liveMemberSQL, projectID); err != nil {
		return fmt.Errorf("store: prune project group members %q: %w", projectID, err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT group_id, resource_kind, resource_name, position FROM project_group_members
		WHERE project_id = ? ORDER BY group_id, position, resource_kind, resource_name`, projectID)
	if err != nil {
		return fmt.Errorf("store: order project group members %q: %w", projectID, err)
	}
	type row struct {
		group, kind, name string
		pos               int
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.group, &r.kind, &r.name, &r.pos); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: order project group members %q: %w", projectID, err)
		}
		all = append(all, r)
	}
	if err := closeRows(rows); err != nil {
		return fmt.Errorf("store: order project group members %q: %w", projectID, err)
	}
	next := 0
	for i, r := range all {
		if i == 0 || all[i-1].group != r.group {
			next = 0
		}
		if r.pos != next {
			if _, err := tx.ExecContext(ctx, `UPDATE project_group_members SET position = ? WHERE project_id = ? AND resource_kind = ? AND resource_name = ?`,
				next, projectID, r.kind, r.name); err != nil {
				return fmt.Errorf("store: renumber project group members %q: %w", projectID, err)
			}
		}
		next++
	}
	return nil
}

// renumberGroups rewrites group positions as 0..n-1, placing moved (if set) at target.
func renumberGroups(ctx context.Context, tx *sql.Tx, projectID, moved string, target int) error {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM project_groups WHERE project_id = ? ORDER BY position, name`, projectID)
	if err != nil {
		return fmt.Errorf("store: order project groups %q: %w", projectID, err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: order project groups %q: %w", projectID, err)
		}
		if id != moved {
			ids = append(ids, id)
		}
	}
	if err := closeRows(rows); err != nil {
		return fmt.Errorf("store: order project groups %q: %w", projectID, err)
	}
	if moved != "" {
		target = min(max(target, 0), len(ids))
		ids = append(ids[:target], append([]string{moved}, ids[target:]...)...)
	}
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE project_groups SET position = ? WHERE id = ?`, i, id); err != nil {
			return fmt.Errorf("store: renumber project group %q: %w", id, err)
		}
	}
	return nil
}

// sameGroupMembers compares kind and name in order, so a plan made on a stale read is detected.
func sameGroupMembers(a, b []ProjectGroupMember) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Name != b[i].Name {
			return false
		}
	}
	return true
}

func isProjectGroupNameConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: project_groups.project_id, project_groups.name")
}

// CreateProjectGroup appends a group at the end of the project's list, refusing past maxGroups.
func (db *DB) CreateProjectGroup(ctx context.Context, projectID, id, name, now string, maxGroups int) (ProjectGroup, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ProjectGroup{}, fmt.Errorf("store: create project group: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM project_groups WHERE project_id = ?`, projectID).Scan(&n); err != nil {
		return ProjectGroup{}, fmt.Errorf("store: count project groups %q: %w", projectID, err)
	}
	if n >= maxGroups {
		return ProjectGroup{}, ErrProjectGroupLimit
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO project_groups (id, project_id, name, position, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, projectID, name, n, now, now); err != nil {
		if isProjectGroupNameConflict(err) {
			return ProjectGroup{}, ErrProjectGroupNameTaken
		}
		if strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			return ProjectGroup{}, ErrProjectNotFound
		}
		return ProjectGroup{}, fmt.Errorf("store: create project group: %w", err)
	}
	if err := renumberGroups(ctx, tx, projectID, "", 0); err != nil {
		return ProjectGroup{}, err
	}
	if err := pruneStaleMembers(ctx, tx, projectID); err != nil {
		return ProjectGroup{}, err
	}
	g, err := getProjectGroup(ctx, tx, projectID, id)
	if err != nil {
		return ProjectGroup{}, err
	}
	if err := tx.Commit(); err != nil {
		return ProjectGroup{}, fmt.Errorf("store: create project group: %w", err)
	}
	return g, nil
}

// UpdateProjectGroup renames and or moves a group; positions of the other groups shift to stay dense.
func (db *DB) UpdateProjectGroup(ctx context.Context, projectID, groupID string, name *string, position *int, now string) (ProjectGroup, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ProjectGroup{}, fmt.Errorf("store: update project group: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE project_groups SET updated_at = ? WHERE id = ? AND project_id = ?`, now, groupID, projectID)
	if err != nil {
		return ProjectGroup{}, fmt.Errorf("store: update project group %q: %w", groupID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ProjectGroup{}, ErrProjectGroupNotFound
	}
	if name != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE project_groups SET name = ? WHERE id = ?`, *name, groupID); err != nil {
			if isProjectGroupNameConflict(err) {
				return ProjectGroup{}, ErrProjectGroupNameTaken
			}
			return ProjectGroup{}, fmt.Errorf("store: rename project group %q: %w", groupID, err)
		}
	}
	if position != nil {
		if err := renumberGroups(ctx, tx, projectID, groupID, *position); err != nil {
			return ProjectGroup{}, err
		}
	}
	if err := pruneStaleMembers(ctx, tx, projectID); err != nil {
		return ProjectGroup{}, err
	}
	g, err := getProjectGroup(ctx, tx, projectID, groupID)
	if err != nil {
		return ProjectGroup{}, err
	}
	if err := tx.Commit(); err != nil {
		return ProjectGroup{}, fmt.Errorf("store: update project group %q: %w", groupID, err)
	}
	return g, nil
}

// DeleteProjectGroup removes the folder only; its apps and databases stay and show as ungrouped.
// basis is the member list the caller authorized against; a different list fails with ErrProjectGroupChanged.
func (db *DB) DeleteProjectGroup(ctx context.Context, projectID, groupID string, basis []ProjectGroupMember) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: delete project group: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := getProjectGroup(ctx, tx, projectID, groupID)
	if err != nil {
		return err
	}
	if !sameGroupMembers(cur.Members, basis) {
		return ErrProjectGroupChanged
	}
	// Explicit member delete: the cascade only fires with foreign_keys enabled.
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_group_members WHERE group_id = ? AND project_id = ?`, groupID, projectID); err != nil {
		return fmt.Errorf("store: delete project group %q members: %w", groupID, err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM project_groups WHERE id = ? AND project_id = ?`, groupID, projectID)
	if err != nil {
		return fmt.Errorf("store: delete project group %q: %w", groupID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrProjectGroupNotFound
	}
	if err := renumberGroups(ctx, tx, projectID, "", 0); err != nil {
		return err
	}
	if err := pruneStaleMembers(ctx, tx, projectID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: delete project group %q: %w", groupID, err)
	}
	return nil
}

// SetProjectGroupMembers replaces the group's members with the ordered list. A member filed in another
// group of the project leaves it in the same transaction; one not in the project fails the whole call.
// basis is the member list the caller planned from; a different list fails with ErrProjectGroupChanged.
func (db *DB) SetProjectGroupMembers(ctx context.Context, projectID, groupID string, members, basis []ProjectGroupMember, now string) (ProjectGroup, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ProjectGroup{}, fmt.Errorf("store: set project group members: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := getProjectGroup(ctx, tx, projectID, groupID)
	if err != nil {
		return ProjectGroup{}, err
	}
	if !sameGroupMembers(cur.Members, basis) {
		return ProjectGroup{}, ErrProjectGroupChanged
	}
	if _, err := tx.ExecContext(ctx, `UPDATE project_groups SET updated_at = ? WHERE id = ? AND project_id = ?`, now, groupID, projectID); err != nil {
		return ProjectGroup{}, fmt.Errorf("store: set project group members %q: %w", groupID, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_group_members WHERE group_id = ? AND project_id = ?`, groupID, projectID); err != nil {
		return ProjectGroup{}, fmt.Errorf("store: clear project group %q members: %w", groupID, err)
	}
	for i, m := range members {
		var table string
		switch m.Kind {
		case ProjectGroupKindApp:
			table = "desired_services"
		case ProjectGroupKindDatabase:
			table = "desired_databases"
		default:
			return ProjectGroup{}, &ProjectGroupMemberError{Kind: m.Kind, Name: m.Name}
		}
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE name = ? AND project_id = ?`, m.Name, projectID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ProjectGroup{}, &ProjectGroupMemberError{Kind: m.Kind, Name: m.Name}
		}
		if err != nil {
			return ProjectGroup{}, fmt.Errorf("store: check %s %q: %w", m.Kind, m.Name, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO project_group_members (group_id, project_id, resource_kind, resource_name, position) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project_id, resource_kind, resource_name) DO UPDATE SET group_id = excluded.group_id, position = excluded.position`,
			groupID, projectID, m.Kind, m.Name, i); err != nil {
			return ProjectGroup{}, fmt.Errorf("store: file %s %q: %w", m.Kind, m.Name, err)
		}
	}
	if err := pruneStaleMembers(ctx, tx, projectID); err != nil {
		return ProjectGroup{}, err
	}
	g, err := getProjectGroup(ctx, tx, projectID, groupID)
	if err != nil {
		return ProjectGroup{}, err
	}
	if err := tx.Commit(); err != nil {
		return ProjectGroup{}, fmt.Errorf("store: set project group members %q: %w", groupID, err)
	}
	return g, nil
}
