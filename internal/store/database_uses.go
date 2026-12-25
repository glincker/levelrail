package store

import (
	"context"
	"fmt"
	"time"
)

// DatabaseUse counts one kind of record that depends on a database.
type DatabaseUse struct {
	Database string
	What     string
	Count    int
}

// DatabaseMention is free text that may name a database host.
type DatabaseMention struct {
	Kind string
	Name string
	Text string
}

// ListDatabaseUses returns every stored record, other than app links, that uses a database.
func (db *DB) ListDatabaseUses(ctx context.Context, now time.Time) ([]DatabaseUse, error) {
	// ref: b8d387580846
	rows, err := db.QueryContext(ctx, `
		SELECT name, what, COUNT(*) FROM (
			SELECT database_name AS name, 'scheduled SQL statement' AS what FROM database_sql_schedules
			UNION ALL SELECT database_name, 'watched query' FROM database_query_watches WHERE enabled = 1
			UNION ALL SELECT parent_name, 'branch made from it' FROM database_branches WHERE parent_name <> '' AND `+branchLiveFilter+`
			UNION ALL SELECT database_name, 'branch record: it is a branch itself' FROM database_branches WHERE `+branchLiveFilter+`
			UNION ALL SELECT database_name, 'read copy' FROM database_copies WHERE role = 'replica'
			UNION ALL SELECT database_name, 'database login' FROM database_access_users
				WHERE state <> ? AND (expires_at IS NULL OR expires_at = '' OR expires_at > ?)
			UNION ALL SELECT database_name, 'preview that owns it' FROM preview_ephemeral_databases
			UNION ALL SELECT database_name, 'preview with a schema in it' FROM preview_database_isolations
			UNION ALL SELECT database_name, 'branch deploy that owns it' FROM branch_deploy_databases
			UNION ALL SELECT seed_database, 'app that seeds its previews from it' FROM preview_app_settings WHERE seed_database <> ''
			UNION ALL SELECT database_name, 'app allowed to seed from it' FROM database_seed_grants
			UNION ALL SELECT new_database_name, 'running restore into it' FROM clone_restores WHERE status = ?
		) GROUP BY name, what ORDER BY name, what
	`, DatabaseAccessStateRevoked, now.UTC().Format(DatabaseAccessTimeLayout), BackupStatusRunning)
	if err != nil {
		return nil, fmt.Errorf("store: list database uses: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DatabaseUse
	for rows.Next() {
		var u DatabaseUse
		if err := rows.Scan(&u.Database, &u.What, &u.Count); err != nil {
			return nil, fmt.Errorf("store: scan database use: %w", err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list database uses: %w", err)
	}
	return out, nil
}

// ListDatabaseMentions returns the task commands, pipelines and external
// database addresses that can reach a database without an app link.
func (db *DB) ListDatabaseMentions(ctx context.Context) ([]DatabaseMention, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT 'scheduled task of app', service_name, command FROM scheduled_tasks
		UNION ALL SELECT 'pipeline', name, yaml FROM pipelines
		UNION ALL SELECT 'project pipeline', name, yaml FROM project_pipelines
		UNION ALL SELECT 'external database', name, host || ' ' || source_container FROM external_databases
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list database mentions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DatabaseMention
	for rows.Next() {
		var m DatabaseMention
		if err := rows.Scan(&m.Kind, &m.Name, &m.Text); err != nil {
			return nil, fmt.Errorf("store: scan database mention: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list database mentions: %w", err)
	}
	return out, nil
}
