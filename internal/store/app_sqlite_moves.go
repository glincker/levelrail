package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrSqliteMoveNotFound means the app has no recorded move.
var ErrSqliteMoveNotFound = errors.New("store: sqlite move not found")

// AppSqliteMove is the state of one app's move from a SQLite file to Postgres.
type AppSqliteMove struct {
	App          string
	Volume       string
	Path         string
	Database     string
	EnvVar       string
	Phase        string
	Detail       string
	Tables       []string
	PrevDatabase string
	PrevField    string
	UpdatedAt    string
}

// SaveAppSqliteMove creates or replaces the app's move.
func (db *DB) SaveAppSqliteMove(ctx context.Context, m AppSqliteMove) error {
	// ref: 964f10590881
	tables, err := json.Marshal(m.Tables)
	if err != nil {
		return fmt.Errorf("store: encode sqlite move tables: %w", err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO app_sqlite_moves (app, volume, path, database_name, env_var, phase, detail, tables, prev_database, prev_field, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(app) DO UPDATE SET volume = excluded.volume, path = excluded.path, database_name = excluded.database_name,
			env_var = excluded.env_var, phase = excluded.phase, detail = excluded.detail, tables = excluded.tables,
			prev_database = excluded.prev_database, prev_field = excluded.prev_field, updated_at = excluded.updated_at
	`, m.App, m.Volume, m.Path, m.Database, m.EnvVar, m.Phase, m.Detail, string(tables), m.PrevDatabase, m.PrevField, nowRFC3339())
	if err != nil {
		return fmt.Errorf("store: save sqlite move of %q: %w", m.App, err)
	}
	return nil
}

// GetAppSqliteMove returns the app's move or ErrSqliteMoveNotFound.
func (db *DB) GetAppSqliteMove(ctx context.Context, app string) (*AppSqliteMove, error) {
	var m AppSqliteMove
	var tables string
	err := db.QueryRowContext(ctx, `SELECT app, volume, path, database_name, env_var, phase, detail, tables, prev_database, prev_field, updated_at
		FROM app_sqlite_moves WHERE app = ?`, app).Scan(&m.App, &m.Volume, &m.Path, &m.Database, &m.EnvVar, &m.Phase, &m.Detail, &tables, &m.PrevDatabase, &m.PrevField, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSqliteMoveNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: get sqlite move of %q: %w", app, err)
	}
	if err := json.Unmarshal([]byte(tables), &m.Tables); err != nil {
		return nil, fmt.Errorf("store: decode sqlite move tables of %q: %w", app, err)
	}
	return &m, nil
}
