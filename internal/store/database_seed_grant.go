package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrDatabaseSeedGrantNotFound is returned when nobody allowed the app to copy the database.
var ErrDatabaseSeedGrantNotFound = errors.New("store: database seed grant not found")

// DatabaseSeedGrant names who allowed AppName to seed its copies from DatabaseName.
type DatabaseSeedGrant struct {
	AppName       string
	DatabaseName  string
	PrincipalType string
	PrincipalID   string
}

// SaveDatabaseSeedGrant records the grant, replacing an earlier one for the same app and database.
func (db *DB) SaveDatabaseSeedGrant(ctx context.Context, g DatabaseSeedGrant) error {
	// ref: 3637e1dba03f
	_, err := db.ExecContext(ctx, `
		INSERT INTO database_seed_grants (app_name, database_name, principal_type, principal_id, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (app_name, database_name) DO UPDATE SET
			principal_type = excluded.principal_type, principal_id = excluded.principal_id, created_at = excluded.created_at
	`, g.AppName, g.DatabaseName, g.PrincipalType, g.PrincipalID, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: save database seed grant for %q: %w", g.AppName, err)
	}
	return nil
}

// GetDatabaseSeedGrant returns ErrDatabaseSeedGrantNotFound when there is none.
func (db *DB) GetDatabaseSeedGrant(ctx context.Context, appName, databaseName string) (DatabaseSeedGrant, error) {
	g := DatabaseSeedGrant{AppName: appName, DatabaseName: databaseName}
	err := db.QueryRowContext(ctx, `SELECT principal_type, principal_id FROM database_seed_grants WHERE app_name = ? AND database_name = ?`,
		appName, databaseName).Scan(&g.PrincipalType, &g.PrincipalID)
	if errors.Is(err, sql.ErrNoRows) {
		return DatabaseSeedGrant{}, ErrDatabaseSeedGrantNotFound
	}
	if err != nil {
		return DatabaseSeedGrant{}, fmt.Errorf("store: load database seed grant for %q: %w", appName, err)
	}
	return g, nil
}
