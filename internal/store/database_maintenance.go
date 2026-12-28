package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// States of a maintenance run.
const (
	MaintenanceRunning   = "running"
	MaintenanceSucceeded = "succeeded"
	MaintenanceFailed    = "failed"
	MaintenanceCancelled = "cancelled"
)

var (
	// ErrMaintenanceBusy means the table already has a running action.
	ErrMaintenanceBusy = errors.New("store: a maintenance run on this table is already running")
	// ErrMaintenanceNotFound means no such run.
	ErrMaintenanceNotFound = errors.New("store: maintenance run not found")
)

// MaintenanceRun is one maintenance action on one table.
type MaintenanceRun struct {
	ID          string
	Database    string
	Schema      string
	Table       string
	Action      string
	State       string
	Error       string
	RequestedBy string
	StartedAt   time.Time
	FinishedAt  time.Time
}

// StartMaintenanceRun records a running action, refusing a second one on the same table.
func (db *DB) StartMaintenanceRun(ctx context.Context, m MaintenanceRun) error {
	// ref: 25189e404899
	_, err := db.ExecContext(ctx, `INSERT INTO database_maintenance (id, database_name, schema_name, table_name, action, state, requested_by, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, m.ID, m.Database, m.Schema, m.Table, m.Action, MaintenanceRunning, m.RequestedBy, m.StartedAt.UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrMaintenanceBusy
	}
	if err != nil {
		return fmt.Errorf("store: start maintenance on %q: %w", m.Database, err)
	}
	return nil
}

// FinishMaintenanceRun ends a run that is still running; a cancelled run keeps its state.
func (db *DB) FinishMaintenanceRun(ctx context.Context, id, state, message string, at time.Time) error {
	_, err := db.ExecContext(ctx, `UPDATE database_maintenance SET state = ?, error = ?, finished_at = ? WHERE id = ? AND state = ?`,
		state, message, at.UTC().Format(time.RFC3339), id, MaintenanceRunning)
	if err != nil {
		return fmt.Errorf("store: finish maintenance %q: %w", id, err)
	}
	return nil
}

const selectMaintenance = `SELECT id, database_name, schema_name, table_name, action, state, error, requested_by, started_at, finished_at FROM database_maintenance`

func scanMaintenance(scan func(...any) error) (MaintenanceRun, error) {
	var m MaintenanceRun
	var started, finished string
	if err := scan(&m.ID, &m.Database, &m.Schema, &m.Table, &m.Action, &m.State, &m.Error, &m.RequestedBy, &started, &finished); err != nil {
		return m, err
	}
	m.StartedAt, _ = time.Parse(time.RFC3339, started)
	m.FinishedAt, _ = time.Parse(time.RFC3339, finished)
	return m, nil
}

// GetMaintenanceRun reads one run of a database.
func (db *DB) GetMaintenanceRun(ctx context.Context, database, id string) (MaintenanceRun, error) {
	m, err := scanMaintenance(db.QueryRowContext(ctx, selectMaintenance+` WHERE database_name = ? AND id = ?`, database, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrMaintenanceNotFound
	}
	if err != nil {
		return m, fmt.Errorf("store: get maintenance %q: %w", id, err)
	}
	return m, nil
}

// ListMaintenanceRuns returns a database's runs, newest first.
func (db *DB) ListMaintenanceRuns(ctx context.Context, database string, limit int) ([]MaintenanceRun, error) {
	rows, err := db.QueryContext(ctx, selectMaintenance+` WHERE database_name = ? ORDER BY started_at DESC, id DESC LIMIT ?`, database, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list maintenance of %q: %w", database, err)
	}
	defer func() { _ = rows.Close() }()
	out := []MaintenanceRun{}
	for rows.Next() {
		m, err := scanMaintenance(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan maintenance of %q: %w", database, err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list maintenance of %q: %w", database, err)
	}
	return out, nil
}
