package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrMeshPortsExhausted is returned when every port in the configured range is taken.
var ErrMeshPortsExhausted = errors.New("store: no free database mesh port in the configured range")

// GetDatabaseMeshPort returns a database's mesh port, 0 when none is allocated.
func (db *DB) GetDatabaseMeshPort(ctx context.Context, name string) (int, error) {
	var port int
	err := db.QueryRowContext(ctx, `SELECT port FROM database_mesh_ports WHERE database_name = ?`, name).Scan(&port)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: get mesh port for database %q: %w", name, err)
	}
	return port, nil
}

// EnsureDatabaseMeshPort returns the database's mesh port, allocating the
// lowest free one in [minPort, maxPort] on first use. Idempotent.
func (db *DB) EnsureDatabaseMeshPort(ctx context.Context, name string, minPort, maxPort int) (int, error) {
	var held int
	var forCopies bool
	err := db.QueryRowContext(ctx, `SELECT port, for_copies FROM database_mesh_ports WHERE database_name = ?`, name).Scan(&held, &forCopies)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("store: get mesh port for database %q: %w", name, err)
	}
	if held != 0 {
		// Another consumer needs it now, so removing the copies must not release it.
		if forCopies {
			if _, err := db.ExecContext(ctx, `UPDATE database_mesh_ports SET for_copies = 0 WHERE database_name = ?`, name); err != nil {
				return 0, fmt.Errorf("store: keep mesh port of database %q: %w", name, err)
			}
		}
		return held, nil
	}
	if minPort <= 0 || maxPort < minPort || maxPort > 65535 {
		return 0, fmt.Errorf("store: invalid database mesh port range %d-%d", minPort, maxPort)
	}
	for attempt := 0; attempt < 3; attempt++ {
		_, err = db.ExecContext(ctx, `
			INSERT INTO database_mesh_ports (database_name, port, created_at)
			SELECT ?, candidate, ? FROM (
				WITH RECURSIVE seq(candidate) AS (SELECT ? UNION ALL SELECT candidate + 1 FROM seq WHERE candidate < ?)
				SELECT candidate FROM seq WHERE candidate NOT IN (SELECT port FROM database_mesh_ports UNION SELECT port FROM database_pooler_mesh_ports) LIMIT 1
			) WHERE true
			ON CONFLICT (database_name) DO NOTHING
		`, name, time.Now().UTC().Format(time.RFC3339Nano), minPort, maxPort)
		if err == nil || !isUniqueViolation(err) {
			break
		}
	}
	if err != nil {
		return 0, fmt.Errorf("store: allocate mesh port for database %q: %w", name, err)
	}
	port, err := db.GetDatabaseMeshPort(ctx, name)
	if err != nil {
		return 0, err
	}
	if port == 0 {
		return 0, ErrMeshPortsExhausted
	}
	return port, nil
}

// CheckDatabaseMeshPort reports what EnsureDatabaseMeshPort would fail with, without reserving.
func (db *DB) CheckDatabaseMeshPort(ctx context.Context, name string, minPort, maxPort int) error {
	if held, err := db.GetDatabaseMeshPort(ctx, name); err != nil || held != 0 {
		return err
	}
	if minPort <= 0 || maxPort < minPort || maxPort > 65535 {
		return fmt.Errorf("store: invalid database mesh port range %d-%d", minPort, maxPort)
	}
	var used int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (
		SELECT port FROM database_mesh_ports UNION SELECT port FROM database_pooler_mesh_ports
	) WHERE port BETWEEN ? AND ?`, minPort, maxPort).Scan(&used)
	if err != nil {
		return fmt.Errorf("store: count used database mesh ports: %w", err)
	}
	if used > maxPort-minPort {
		return ErrMeshPortsExhausted
	}
	return nil
}

// EnsureDatabaseCopyMeshPort reserves a port for read copies. One that was
// already there keeps its owner and outlives them.
func (db *DB) EnsureDatabaseCopyMeshPort(ctx context.Context, name string, minPort, maxPort int) error {
	if port, err := db.GetDatabaseMeshPort(ctx, name); err != nil || port != 0 {
		return err
	}
	if _, err := db.EnsureDatabaseMeshPort(ctx, name, minPort, maxPort); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE database_mesh_ports SET for_copies = 1 WHERE database_name = ?`, name); err != nil {
		return fmt.Errorf("store: mark mesh port of database %q: %w", name, err)
	}
	return nil
}

// DeleteDatabaseMeshPort releases a database's mesh port.
func (db *DB) DeleteDatabaseMeshPort(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM database_mesh_ports WHERE database_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete mesh port for database %q: %w", name, err)
	}
	return nil
}

// GetDatabasePoolerMeshPort returns the mesh port of a database's pooler, 0 when none.
func (db *DB) GetDatabasePoolerMeshPort(ctx context.Context, name string) (int, error) {
	var port int
	err := db.QueryRowContext(ctx, `SELECT port FROM database_pooler_mesh_ports WHERE database_name = ?`, name).Scan(&port)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: get pooler mesh port for database %q: %w", name, err)
	}
	return port, nil
}

// EnsureDatabasePoolerMeshPort allocates the pooler's mesh port from the same
// range as database ports, never colliding with either table. Idempotent.
func (db *DB) EnsureDatabasePoolerMeshPort(ctx context.Context, name string, minPort, maxPort int) (int, error) {
	if port, err := db.GetDatabasePoolerMeshPort(ctx, name); err != nil || port != 0 {
		return port, err
	}
	if minPort <= 0 || maxPort < minPort || maxPort > 65535 {
		return 0, fmt.Errorf("store: invalid database mesh port range %d-%d", minPort, maxPort)
	}
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		_, err = db.ExecContext(ctx, `
			INSERT INTO database_pooler_mesh_ports (database_name, port, created_at)
			SELECT ?, candidate, ? FROM (
				WITH RECURSIVE seq(candidate) AS (SELECT ? UNION ALL SELECT candidate + 1 FROM seq WHERE candidate < ?)
				SELECT candidate FROM seq WHERE candidate NOT IN (SELECT port FROM database_mesh_ports UNION SELECT port FROM database_pooler_mesh_ports) LIMIT 1
			) WHERE true
			ON CONFLICT (database_name) DO NOTHING
		`, name, time.Now().UTC().Format(time.RFC3339Nano), minPort, maxPort)
		if err == nil || !isUniqueViolation(err) {
			break
		}
	}
	if err != nil {
		return 0, fmt.Errorf("store: allocate pooler mesh port for database %q: %w", name, err)
	}
	port, err := db.GetDatabasePoolerMeshPort(ctx, name)
	if err != nil {
		return 0, err
	}
	if port == 0 {
		return 0, ErrMeshPortsExhausted
	}
	return port, nil
}

// DeleteDatabasePoolerMeshPort releases a database's pooler mesh port.
func (db *DB) DeleteDatabasePoolerMeshPort(ctx context.Context, name string) error {
	if _, err := db.ExecContext(ctx, `DELETE FROM database_pooler_mesh_ports WHERE database_name = ?`, name); err != nil {
		return fmt.Errorf("store: delete pooler mesh port for database %q: %w", name, err)
	}
	return nil
}
