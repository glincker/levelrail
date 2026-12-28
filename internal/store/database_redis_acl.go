package store

import (
	"context"
	"fmt"
)

// DatabaseRedisACL is one managed Redis login. Only the password hash is stored.
type DatabaseRedisACL struct {
	Database     string
	Role         string
	PasswordHash string
	Preset       string
	Enabled      bool
}

// PutDatabaseRedisACL creates or replaces a login.
func (db *DB) PutDatabaseRedisACL(ctx context.Context, a DatabaseRedisACL) error {
	// ref: 2c6d93f7f6a2
	_, err := db.ExecContext(ctx, `
		INSERT INTO database_redis_acl (database_name, role, password_hash, preset, enabled) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(database_name, role) DO UPDATE SET password_hash = excluded.password_hash,
			preset = excluded.preset, enabled = excluded.enabled
	`, a.Database, a.Role, a.PasswordHash, a.Preset, a.Enabled)
	if err != nil {
		return fmt.Errorf("store: save redis login %q of %q: %w", a.Role, a.Database, err)
	}
	return nil
}

// ListDatabaseRedisACLs returns the logins of one database, or of all when database is empty.
func (db *DB) ListDatabaseRedisACLs(ctx context.Context, database string) ([]DatabaseRedisACL, error) {
	rows, err := db.QueryContext(ctx, `SELECT database_name, role, password_hash, preset, enabled
		FROM database_redis_acl WHERE ? = '' OR database_name = ? ORDER BY database_name, role`, database, database)
	if err != nil {
		return nil, fmt.Errorf("store: list redis logins: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DatabaseRedisACL
	for rows.Next() {
		var a DatabaseRedisACL
		if err := rows.Scan(&a.Database, &a.Role, &a.PasswordHash, &a.Preset, &a.Enabled); err != nil {
			return nil, fmt.Errorf("store: scan redis login: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteDatabaseRedisACL forgets one login.
func (db *DB) DeleteDatabaseRedisACL(ctx context.Context, database, role string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM database_redis_acl WHERE database_name = ? AND role = ?`, database, role); err != nil {
		return fmt.Errorf("store: delete redis login %q of %q: %w", role, database, err)
	}
	return nil
}
