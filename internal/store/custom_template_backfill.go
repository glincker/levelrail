package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (db *DB) customTemplateHasTeamColumn(ctx context.Context) bool {
	// ref: 25c957a0fc3f
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('custom_templates') WHERE name = 'team_id'`).Scan(&n)
	return err == nil && n > 0
}

// backfillCustomTemplateTeams gives rows saved before team ownership the project and team of
// their source app, but only when that app (matched by service name, app id or app name) already
// existed when the template was saved. A recreated name stays unowned (default team).
func (db *DB) backfillCustomTemplateTeams(ctx context.Context) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, source_app, created_at FROM custom_templates WHERE source_app != '' AND team_id IS NULL`)
	if err != nil {
		return 0, fmt.Errorf("list templates: %w", err)
	}
	type tpl struct{ id, app, created string }
	var todo []tpl
	for rows.Next() {
		var t tpl
		if err := rows.Scan(&t.id, &t.app, &t.created); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("scan template: %w", err)
		}
		todo = append(todo, t)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate templates: %w", err)
	}
	_ = rows.Close()
	done := 0
	for _, t := range todo {
		var project, team string
		err := db.QueryRowContext(ctx, `
			SELECT s.project_id, COALESCE(p.org_id, 'org_default')
			FROM desired_services s JOIN apps a ON a.id = s.app_id JOIN projects p ON p.id = s.project_id
			WHERE (s.name = ?1 OR a.id = ?1 OR a.name = ?1) AND a.created_at <= ?2
			ORDER BY s.name LIMIT 1`, t.app, t.created).Scan(&project, &team)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return 0, fmt.Errorf("find source of %s: %w", t.id, err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE custom_templates SET source_project_id = ?, team_id = ? WHERE id = ?`, project, team, t.id); err != nil {
			return 0, fmt.Errorf("update %s: %w", t.id, err)
		}
		done++
	}
	return done, nil
}
