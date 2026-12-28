package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// DrillAssertion is the query a database's drills must satisfy.
type DrillAssertion struct {
	Database string
	Query    string
	// Op is at_least, equals or true.
	Op       string
	Expected string
}

// GetDrillAssertion returns the assertion, false when none is set.
func (db *DB) GetDrillAssertion(ctx context.Context, database string) (DrillAssertion, bool, error) {
	// ref: f30a7afcf8ad
	a := DrillAssertion{Database: database}
	err := db.QueryRowContext(ctx, `SELECT query, op, expected FROM drill_assertions WHERE database_name = ?`, database).Scan(&a.Query, &a.Op, &a.Expected)
	if errors.Is(err, sql.ErrNoRows) {
		return a, false, nil
	}
	if err != nil {
		return a, false, fmt.Errorf("store: get drill assertion for %q: %w", database, err)
	}
	return a, true, nil
}

// SetDrillAssertion saves the assertion, or removes it when the query is empty.
func (db *DB) SetDrillAssertion(ctx context.Context, a DrillAssertion) error {
	var err error
	if a.Query == "" {
		_, err = db.ExecContext(ctx, `DELETE FROM drill_assertions WHERE database_name = ?`, a.Database)
	} else {
		_, err = db.ExecContext(ctx, `INSERT INTO drill_assertions (database_name, query, op, expected, updated_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (database_name) DO UPDATE SET query = excluded.query, op = excluded.op, expected = excluded.expected, updated_at = excluded.updated_at`,
			a.Database, a.Query, a.Op, a.Expected, time.Now().UTC().Format(time.RFC3339))
	}
	if err != nil {
		return fmt.Errorf("store: set drill assertion for %q: %w", a.Database, err)
	}
	return nil
}
