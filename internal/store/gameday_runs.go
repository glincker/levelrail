package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrGameDayRunNotFound is returned when no game day was ever run.
var ErrGameDayRunNotFound = errors.New("store: game day run not found")

// GameDayRun is one saved game day report; Report is its JSON.
type GameDayRun struct {
	ID         string
	State      string
	StartedAt  string
	FinishedAt string
	Report     string
}

// SaveGameDayRun inserts or replaces a run by ID.
func (db *DB) SaveGameDayRun(ctx context.Context, r GameDayRun) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO gameday_runs (id, state, started_at, finished_at, report)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET state = excluded.state, finished_at = excluded.finished_at, report = excluded.report
	`, r.ID, r.State, r.StartedAt, r.FinishedAt, r.Report)
	if err != nil {
		return fmt.Errorf("store: save game day run %q: %w", r.ID, err)
	}
	return nil
}

// LatestGameDayRun returns the most recently started run.
func (db *DB) LatestGameDayRun(ctx context.Context) (GameDayRun, error) {
	var r GameDayRun
	err := db.QueryRowContext(ctx, `
		SELECT id, state, started_at, finished_at, report FROM gameday_runs ORDER BY started_at DESC, id DESC LIMIT 1
	`).Scan(&r.ID, &r.State, &r.StartedAt, &r.FinishedAt, &r.Report)
	if errors.Is(err, sql.ErrNoRows) {
		return GameDayRun{}, ErrGameDayRunNotFound
	}
	if err != nil {
		return GameDayRun{}, fmt.Errorf("store: latest game day run: %w", err)
	}
	return r, nil
}
