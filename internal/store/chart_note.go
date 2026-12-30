package store

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

// ErrChartNoteNotFound is returned when an app has no chart note with the id.
var ErrChartNoteNotFound = errors.New("store: chart note not found")

// ErrChartNoteLimit is returned when an app already holds its most chart notes.
var ErrChartNoteLimit = errors.New("store: chart note limit reached")

// ChartNote is one user note on an app's charts (migrations/4640).
type ChartNote struct {
	ID        string
	AppName   string
	At        time.Time
	Text      string
	Author    string
	CreatedAt time.Time
}

// AddChartNote stores a note, filling its ID and CreatedAt, unless the app already holds maxPerApp.
func (db *DB) AddChartNote(ctx context.Context, n ChartNote, maxPerApp int) (ChartNote, error) {
	// ref: 7bba10036fc0
	n.ID = rand.Text()
	n.At = n.At.UTC().Truncate(time.Millisecond)
	n.CreatedAt = time.Now().UTC()
	// The count is part of the INSERT so concurrent requests cannot pass the cap.
	res, err := db.ExecContext(ctx, `INSERT INTO app_chart_notes (id, app_name, at_ms, text, author, created_at)
		SELECT ?, ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM app_chart_notes WHERE app_name = ?) < ?`,
		n.ID, n.AppName, n.At.UnixMilli(), n.Text, n.Author, n.CreatedAt.Format(time.RFC3339Nano), n.AppName, maxPerApp)
	if err != nil {
		return ChartNote{}, fmt.Errorf("store: add chart note for %q: %w", n.AppName, err)
	}
	added, err := res.RowsAffected()
	if err != nil {
		return ChartNote{}, fmt.Errorf("store: add chart note for %q: rows affected: %w", n.AppName, err)
	}
	if added == 0 {
		return ChartNote{}, ErrChartNoteLimit
	}
	return n, nil
}

// ListChartNotes returns an app's newest limit notes by marked time.
func (db *DB) ListChartNotes(ctx context.Context, app string, limit int) ([]ChartNote, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT id, at_ms, text, author, created_at FROM app_chart_notes
		WHERE app_name = ? ORDER BY at_ms DESC, id LIMIT ?`, app, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list chart notes of %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []ChartNote
	for rows.Next() {
		n := ChartNote{AppName: app}
		var atMS int64
		var created string
		if err := rows.Scan(&n.ID, &atMS, &n.Text, &n.Author, &created); err != nil {
			return nil, fmt.Errorf("store: scan chart note of %q: %w", app, err)
		}
		n.At = time.UnixMilli(atMS).UTC()
		if n.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
			return nil, fmt.Errorf("store: chart note %q created_at: %w", n.ID, err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list chart notes of %q: %w", app, err)
	}
	return out, nil
}

// DeleteChartNote removes one note of the app.
func (db *DB) DeleteChartNote(ctx context.Context, app, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM app_chart_notes WHERE app_name = ? AND id = ?`, app, id)
	if err != nil {
		return fmt.Errorf("store: delete chart note %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: delete chart note %q: rows affected: %w", id, err)
	}
	if n == 0 {
		return ErrChartNoteNotFound
	}
	return nil
}
