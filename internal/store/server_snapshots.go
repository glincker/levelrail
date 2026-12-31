package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ErrServerSnapshotNotFound is returned when no snapshot matches.
var ErrServerSnapshotNotFound = errors.New("store: server snapshot not found")

// snapshotTimeLayout is fixed width, so text order is time order.
const snapshotTimeLayout = "2006-01-02T15:04:05.000000000Z"

// ServerSnapshot is one stored state of the server. The JSON fields and Doc
// are owned by the caller; the store never reads inside them.
type ServerSnapshot struct {
	ID         int64
	At         time.Time
	Hash       string
	Label      string
	Pinned     bool
	Causes     string
	Counts     string
	Changes    string
	Warnings   string
	Unreadable string
	// Doc is filled by the single row reads only.
	Doc []byte
}

// AddServerSnapshot inserts s and returns its id.
func (db *DB) AddServerSnapshot(ctx context.Context, s ServerSnapshot) (int64, error) {
	// ref: ebf5611c91f4
	res, err := db.ExecContext(ctx, `
		INSERT INTO server_snapshots (at, hash, label, pinned, causes, counts, changes, warnings, unreadable, doc)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, s.At.UTC().Format(snapshotTimeLayout), s.Hash, s.Label, s.Pinned, s.Causes, s.Counts, s.Changes, s.Warnings, s.Unreadable, s.Doc)
	if err != nil {
		return 0, fmt.Errorf("store: add server snapshot: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: add server snapshot: %w", err)
	}
	return id, nil
}

const snapshotColumns = `id, at, hash, label, pinned, causes, counts, changes, warnings, unreadable`

func scanServerSnapshot(scan func(...any) error, extra ...any) (ServerSnapshot, error) {
	var s ServerSnapshot
	var at string
	dest := append([]any{&s.ID, &at, &s.Hash, &s.Label, &s.Pinned, &s.Causes, &s.Counts, &s.Changes, &s.Warnings, &s.Unreadable}, extra...)
	if err := scan(dest...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s, ErrServerSnapshotNotFound
		}
		return s, fmt.Errorf("store: scan server snapshot: %w", err)
	}
	s.At, _ = time.Parse(snapshotTimeLayout, at)
	return s, nil
}

// ListServerSnapshots returns rows newest first, without Doc. before limits to
// ids under it and a non zero until to rows recorded at or before that time.
func (db *DB) ListServerSnapshots(ctx context.Context, before int64, until time.Time, limit int) ([]ServerSnapshot, error) {
	at := ""
	if !until.IsZero() {
		at = until.UTC().Format(snapshotTimeLayout)
	}
	rows, err := db.reader().QueryContext(ctx, `SELECT `+snapshotColumns+` FROM server_snapshots
		WHERE (? <= 0 OR id < ?) AND (? = '' OR at <= ?) ORDER BY id DESC LIMIT ?`, before, before, at, at, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list server snapshots: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ServerSnapshot
	for rows.Next() {
		s, err := scanServerSnapshot(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list server snapshots: %w", err)
	}
	return out, nil
}

// GetServerSnapshot returns one row with its Doc.
func (db *DB) GetServerSnapshot(ctx context.Context, id int64) (ServerSnapshot, error) {
	var doc []byte
	s, err := scanServerSnapshot(db.reader().QueryRowContext(ctx, `SELECT `+snapshotColumns+`, doc FROM server_snapshots WHERE id = ?`, id).Scan, &doc)
	s.Doc = doc
	return s, err
}

// LatestServerSnapshot returns the newest row with its Doc.
func (db *DB) LatestServerSnapshot(ctx context.Context) (ServerSnapshot, error) {
	var doc []byte
	s, err := scanServerSnapshot(db.QueryRowContext(ctx, `SELECT `+snapshotColumns+`, doc FROM server_snapshots ORDER BY id DESC LIMIT 1`).Scan, &doc)
	s.Doc = doc
	return s, err
}

// UpdateServerSnapshot changes the label or the pin; nil leaves a field alone.
func (db *DB) UpdateServerSnapshot(ctx context.Context, id int64, label *string, pinned *bool) error {
	res, err := db.ExecContext(ctx, `UPDATE server_snapshots SET label = COALESCE(?, label), pinned = COALESCE(?, pinned) WHERE id = ?`, label, pinned, id)
	if err != nil {
		return fmt.Errorf("store: update server snapshot: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: update server snapshot: %w", err)
	}
	if n == 0 {
		return ErrServerSnapshotNotFound
	}
	return nil
}

// PruneServerSnapshots deletes unpinned rows older than cutoff or beyond the
// newest keepMax. The newest row is never deleted.
func (db *DB) PruneServerSnapshots(ctx context.Context, cutoff time.Time, keepMax int) error {
	_, err := db.ExecContext(ctx, `DELETE FROM server_snapshots WHERE pinned = 0
		AND id != (SELECT MAX(id) FROM server_snapshots)
		AND (at < ? OR id NOT IN (SELECT id FROM server_snapshots ORDER BY id DESC LIMIT ?))`,
		cutoff.UTC().Format(snapshotTimeLayout), keepMax)
	if err != nil {
		return fmt.Errorf("store: prune server snapshots: %w", err)
	}
	return nil
}
