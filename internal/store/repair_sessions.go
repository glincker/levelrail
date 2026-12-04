package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrRepairSessionNotFound is returned for an unknown repair session.
var ErrRepairSessionNotFound = errors.New("store: repair session not found")

// ErrRepairSessionConflict is returned when someone else changed the session first.
var ErrRepairSessionConflict = errors.New("store: repair session changed concurrently")

// RepairSessionRow is one stored repair session; Data is its JSON document.
type RepairSessionRow struct {
	ID        string
	App       string
	Status    string
	Rev       int
	Data      []byte
	CreatedAt time.Time
	UpdatedAt time.Time
}

// InsertRepairSession stores a new session at revision 1.
func (db *DB) InsertRepairSession(ctx context.Context, r RepairSessionRow) error {
	// ref: c10d296b9cde
	_, err := db.ExecContext(ctx, `INSERT INTO repair_sessions (id, app, status, rev, data, created_at, updated_at)
		VALUES (?, ?, ?, 1, ?, ?, ?)`, r.ID, r.App, r.Status, string(r.Data),
		r.CreatedAt.UTC().Format(time.RFC3339Nano), r.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("store: insert repair session: %w", err)
	}
	return nil
}

// UpdateRepairSession writes r only if the stored revision is still r.Rev.
func (db *DB) UpdateRepairSession(ctx context.Context, r RepairSessionRow) error {
	res, err := db.ExecContext(ctx, `UPDATE repair_sessions SET status = ?, rev = rev + 1, data = ?, updated_at = ?
		WHERE id = ? AND rev = ?`, r.Status, string(r.Data), r.UpdatedAt.UTC().Format(time.RFC3339Nano), r.ID, r.Rev)
	if err != nil {
		return fmt.Errorf("store: update repair session %q: %w", r.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update repair session %q: %w", r.ID, err)
	}
	if n == 0 {
		return ErrRepairSessionConflict
	}
	return nil
}

const repairSessionColumns = `id, app, status, rev, data, created_at, updated_at`

// GetRepairSession returns the session id of app.
func (db *DB) GetRepairSession(ctx context.Context, app, id string) (RepairSessionRow, error) {
	r, err := scanRepairSession(db.QueryRowContext(ctx,
		`SELECT `+repairSessionColumns+` FROM repair_sessions WHERE id = ? AND app = ?`, id, app).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return RepairSessionRow{}, ErrRepairSessionNotFound
	}
	if err != nil {
		return RepairSessionRow{}, fmt.Errorf("store: get repair session %q: %w", id, err)
	}
	return r, nil
}

// ListRepairSessions returns app's newest sessions first.
func (db *DB) ListRepairSessions(ctx context.Context, app string, limit int) ([]RepairSessionRow, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT `+repairSessionColumns+` FROM repair_sessions WHERE app = ? ORDER BY created_at DESC, id DESC LIMIT ?`, app, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list repair sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []RepairSessionRow
	for rows.Next() {
		r, err := scanRepairSession(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan repair session: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanRepairSession(scan func(...any) error) (RepairSessionRow, error) {
	var r RepairSessionRow
	var data, created, updated string
	if err := scan(&r.ID, &r.App, &r.Status, &r.Rev, &data, &created, &updated); err != nil {
		return RepairSessionRow{}, err
	}
	r.Data = []byte(data)
	r.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	r.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return r, nil
}
