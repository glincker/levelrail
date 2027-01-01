package store

import (
	"context"
	"database/sql"
	"fmt"
)

type guardedColumn struct {
	table string
	name  string
	ddl   string
}

// guardedColumns lists columns a migration adds only when missing, because a
// pre-release build already applied them under an earlier version number.
var guardedColumns = map[int][]guardedColumn{
	3800: {
		{"agents", "max_deploys_per_day", "INTEGER NOT NULL DEFAULT 0"},
		{"agents", "max_deletes_per_day", "INTEGER NOT NULL DEFAULT 0"},
	},
	4760: {
		{"terminal_recordings", "command", "TEXT NOT NULL DEFAULT ''"},
		{"terminal_recordings", "wrapped_key", "BLOB NOT NULL DEFAULT x''"},
	},
}

func addGuardedColumns(ctx context.Context, tx *sql.Tx, version int) error {
	// ref: 0983c0140684
	for _, c := range guardedColumns[version] {
		var n int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, c.table, c.name).Scan(&n); err != nil {
			return fmt.Errorf("inspect %s.%s: %w", c.table, c.name, err)
		}
		if n > 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, c.table, c.name, c.ddl)); err != nil {
			return fmt.Errorf("add column %s.%s: %w", c.table, c.name, err)
		}
	}
	return nil
}
