package store

import (
	"context"
	"path/filepath"
	"testing"
)

// TestMigration3800_FreshDatabase checks the budget columns and counts table appear on a clean upgrade.
func TestMigration3800_FreshDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3795))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, `INSERT INTO agents (id, owner_user_id, name, client_kind, status, abilities, created_at, expires_at) VALUES ('a1','u1','bot','cli','active','[]','now','later')`); err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() { _ = cur.Close() }()
	var deploys, deletes int
	if err := cur.QueryRowContext(ctx, `SELECT max_deploys_per_day, max_deletes_per_day FROM agents WHERE id='a1'`).Scan(&deploys, &deletes); err != nil || deploys != 0 || deletes != 0 {
		t.Fatalf("columns = %d %d, %v", deploys, deletes, err)
	}
}

// TestMigration3800_AlreadyApplied covers a database where an earlier build applied the same schema as 3796.
func TestMigration3800_AlreadyApplied(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(3795))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`ALTER TABLE agents ADD COLUMN max_deploys_per_day INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE agents ADD COLUMN max_deletes_per_day INTEGER NOT NULL DEFAULT 0`,
		`CREATE TABLE agent_action_counts (agent_id TEXT NOT NULL, day TEXT NOT NULL, kind TEXT NOT NULL, count INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (agent_id, day, kind))`,
		`INSERT INTO schema_migrations (version, name) VALUES (3796, 'agent_budgets')`,
		`INSERT INTO agents (id, owner_user_id, name, client_kind, status, abilities, created_at, expires_at, max_deploys_per_day, max_deletes_per_day) VALUES ('a1','u1','bot','cli','active','[]','now','later', 5, 2)`,
		`INSERT INTO agent_action_counts (agent_id, day, kind, count) VALUES ('a1','2026-12-11','deploy',3)`,
	} {
		if _, err := old.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	_ = old.Close()
	cur, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade over applied schema: %v", err)
	}
	defer func() { _ = cur.Close() }()
	var deploys, deletes, count int
	if err := cur.QueryRowContext(ctx, `SELECT max_deploys_per_day, max_deletes_per_day FROM agents WHERE id='a1'`).Scan(&deploys, &deletes); err != nil || deploys != 5 || deletes != 2 {
		t.Fatalf("agent caps = %d %d, %v", deploys, deletes, err)
	}
	if err := cur.QueryRowContext(ctx, `SELECT count FROM agent_action_counts WHERE agent_id='a1'`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("counts = %d, %v", count, err)
	}
}
